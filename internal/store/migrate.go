package store

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"surgistock/migrations"
)

// Migrate aplica las migraciones embebidas que aún no estén registradas.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("crear tabla de migraciones: %w", err)
	}

	applied := map[string]bool{}
	rows, err := s.db.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("leer migraciones aplicadas: %w", err)
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return err
		}
		applied[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("leer migraciones embebidas: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		if applied[name] {
			continue
		}
		raw, err := migrations.FS.ReadFile(name)
		if err != nil {
			return fmt.Errorf("leer %s: %w", name, err)
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, stmt := range splitStatements(string(raw)) {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				tx.Rollback()
				return fmt.Errorf("aplicar %s: %w", name, err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, applied_at) VALUES (?, strftime('%Y-%m-%dT%H:%M:%SZ','now'))`,
			name); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit %s: %w", name, err)
		}
	}
	return nil
}

// splitStatements divide un archivo SQL en sentencias, respetando comillas
// simples, identificadores entre comillas dobles y comentarios de línea.
func splitStatements(sqlText string) []string {
	var (
		stmts                             []string
		current                           strings.Builder
		inSingle, inDouble, inLineComment bool
	)
	flush := func() {
		stmt := strings.TrimSpace(current.String())
		current.Reset()
		if stmt != "" {
			stmts = append(stmts, stmt)
		}
	}
	for i := 0; i < len(sqlText); i++ {
		c := sqlText[i]
		if inLineComment {
			current.WriteByte(c)
			if c == '\n' {
				inLineComment = false
			}
			continue
		}
		switch {
		case !inSingle && !inDouble && c == '-' && i+1 < len(sqlText) && sqlText[i+1] == '-':
			inLineComment = true
			current.WriteByte(c)
		case !inDouble && c == '\'':
			if inSingle && i+1 < len(sqlText) && sqlText[i+1] == '\'' {
				current.WriteByte(c)
				i++
				current.WriteByte(sqlText[i])
				continue
			}
			inSingle = !inSingle
			current.WriteByte(c)
		case !inSingle && c == '"':
			inDouble = !inDouble
			current.WriteByte(c)
		case !inSingle && !inDouble && c == ';':
			flush()
		default:
			current.WriteByte(c)
		}
	}
	flush()
	return stmts
}
