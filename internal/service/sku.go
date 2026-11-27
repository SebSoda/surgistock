package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"surgistock/internal/domain"
)

// categoryNames devuelve el nombre del nodo raíz y del hijo (vacío si es raíz).
func categoryNames(ctx context.Context, tx *sql.Tx, categoryID string) (string, string, error) {
	var (
		name   string
		parent sql.NullString
	)
	err := tx.QueryRowContext(ctx, `SELECT name, parent_id FROM categories WHERE id = ?`, categoryID).
		Scan(&name, &parent)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", domain.ErrNotFound
	}
	if err != nil {
		return "", "", err
	}
	if !parent.Valid {
		return name, "", nil
	}
	var parentName string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM categories WHERE id = ?`, parent.String).Scan(&parentName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return name, "", nil
		}
		return "", "", err
	}
	return parentName, name, nil
}

// nextSKU genera el correlativo de forma atómica dentro de la transacción.
// Formato: [CAT]-[SUB]-[HASH4]-[>=1000]. El hash de 4 caracteres deriva del ID
// de la categoría hoja, de modo que dos categorías con las mismas iniciales
// nunca comparten prefijo ni correlativo.
func nextSKU(ctx context.Context, tx *sql.Tx, categoryID string) (string, string, error) {
	rootName, childName, err := categoryNames(ctx, tx, categoryID)
	if err != nil {
		return "", "", err
	}
	catName := rootName
	subName := childName
	if subName == "" {
		subName = "GE"
	}
	prefix := domain.TwoLetterCode(catName) + "-" + domain.TwoLetterCode(subName) + "-" + domain.CategoryHash(categoryID)

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO sku_sequences (prefix, last_number) VALUES (?, 1000)
		ON CONFLICT(prefix) DO UPDATE SET last_number = last_number + 1`, prefix); err != nil {
		return "", "", fmt.Errorf("actualizar secuencia de SKU: %w", err)
	}
	var number int
	if err := tx.QueryRowContext(ctx, `SELECT last_number FROM sku_sequences WHERE prefix = ?`, prefix).Scan(&number); err != nil {
		return "", "", err
	}
	return fmt.Sprintf("%s-%d", prefix, number), prefix, nil
}

// ensureUniqueSKU valida que el SKU no exista en otro producto.
func ensureUniqueSKU(ctx context.Context, tx *sql.Tx, sku, excludeID string) error {
	var found string
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM products WHERE sku = ? COLLATE NOCASE AND id <> ?`, sku, excludeID).Scan(&found)
	if err == nil {
		return FieldErrors{"sku": "El SKU " + sku + " ya está registrado."}
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

// normalizeSKU deja el código en mayúsculas y sin espacios sobrantes.
func normalizeSKU(sku string) string {
	return strings.ToUpper(strings.TrimSpace(sku))
}
