package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// Store encapsula la conexión SQLite y las lecturas del sistema.
// Las mutaciones transaccionales viven en el paquete service.
type Store struct {
	db *sql.DB
}

// Open abre (y crea si hace falta) la base de datos, aplicando pragmas seguros.
func Open(path string) (*Store, error) {
	if path == "" {
		path = filepath.Join("data", "surgistock.db")
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("crear directorio de datos: %w", err)
		}
	}

	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)" +
		"&_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(NORMAL)" +
		"&_pragma=foreign_keys(1)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("abrir sqlite: %w", err)
	}
	// SQLite serializa escrituras; una sola conexión evita "database is locked".
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	return &Store{db: db}, nil
}

// DB expone la conexión para las transacciones del servicio.
func (s *Store) DB() *sql.DB { return s.db }

// Close cierra la base de datos.
func (s *Store) Close() error { return s.db.Close() }

// ScanRow es la interfaz común entre *sql.Row y *sql.Rows.
type ScanRow interface {
	Scan(dest ...any) error
}

// ErrNotFound se devuelve cuando una consulta no encuentra filas.
var ErrNotFound = errors.New("registro no encontrado")

const timeLayout = time.RFC3339Nano

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(raw string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func nullableTime(v sql.NullString) *time.Time {
	if !v.Valid || v.String == "" {
		return nil
	}
	t := parseTime(v.String)
	return &t
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
