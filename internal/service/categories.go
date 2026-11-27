package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"surgistock/internal/domain"
)

// CreateCategory crea una categoría raíz o una subcategoría.
func (s *Service) CreateCategory(ctx context.Context, name, parentID string) (domain.Category, error) {
	name = trimOrEmpty(name)
	if name == "" {
		return domain.Category{}, FieldErrors{"name": "El nombre de la categoría es obligatorio."}
	}
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.Category{}, err
	}
	defer tx.Rollback()

	var parent *string
	if strings.TrimSpace(parentID) != "" {
		if _, err := getCategoryTx(ctx, tx, parentID); err != nil {
			return domain.Category{}, FieldErrors{"parent_id": "La categoría padre no existe."}
		}
		id := parentID
		parent = &id
	}
	id, err := findOrCreateCategoryTx(ctx, tx, parent, name)
	if err != nil {
		return domain.Category{}, err
	}
	if err := insertAudit(ctx, tx, "category", id, "create", nil, map[string]string{"name": name}); err != nil {
		return domain.Category{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Category{}, err
	}
	return s.st.GetCategory(ctx, id)
}

// RenameCategory cambia el nombre de un nodo (sin tocar productos: usan FK).
func (s *Service) RenameCategory(ctx context.Context, id, newName string) error {
	newName = trimOrEmpty(newName)
	if newName == "" {
		return FieldErrors{"name": "El nuevo nombre no puede estar vacío."}
	}
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	current, err := getCategoryTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if current.Name == newName {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE categories SET name = ?, updated_at = ? WHERE id = ?`,
		newName, formatTime(nowUTC()), id); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return FieldErrors{"name": "Ya existe una categoría con ese nombre en el mismo nivel."}
		}
		return err
	}
	if err := insertAudit(ctx, tx, "category", id, "rename",
		map[string]string{"name": current.Name}, map[string]string{"name": newName}); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteCategory elimina un nodo y su subárbol, reasignando productos si hace falta.
func (s *Service) DeleteCategory(ctx context.Context, id, destinationID string) error {
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	current, err := getCategoryTx(ctx, tx, id)
	if err != nil {
		return err
	}

	ids, err := subtreeTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if destinationID != "" {
		for _, sub := range ids {
			if sub == destinationID {
				return FieldErrors{"destination_id": "No puedes mover los productos al nodo que estás eliminando."}
			}
		}
	}
	subPlaceholders := make([]string, len(ids))
	subArgs := make([]any, len(ids))
	for i, sub := range ids {
		subPlaceholders[i] = "?"
		subArgs[i] = sub
	}
	var productCount int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM products WHERE deleted_at IS NULL AND category_id IN (`+
			strings.Join(subPlaceholders, ",")+`)`, subArgs...).Scan(&productCount); err != nil {
		return err
	}
	if productCount > 0 && destinationID == "" {
		return domain.ErrCategoryHasData
	}
	if destinationID != "" {
		if _, err := getCategoryTx(ctx, tx, destinationID); err != nil {
			return FieldErrors{"destination_id": "La categoría de destino no existe."}
		}
		placeholders := make([]string, len(ids))
		args := []any{destinationID, formatTime(nowUTC())}
		for i, sub := range ids {
			placeholders[i] = "?"
			args = append(args, sub)
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE products SET category_id = ?, updated_at = ? WHERE category_id IN (`+strings.Join(placeholders, ",")+`)`,
			args...); err != nil {
			return fmt.Errorf("reasignar productos: %w", err)
		}
	}

	// ids viene ordenado de hijos a raíz, respetando la FK ON DELETE RESTRICT.
	for _, sub := range ids {
		if _, err := tx.ExecContext(ctx, `DELETE FROM categories WHERE id = ?`, sub); err != nil {
			return fmt.Errorf("eliminar categoría: %w", err)
		}
	}
	if err := insertAudit(ctx, tx, "category", id, "delete",
		map[string]string{"name": current.Name}, map[string]string{"destination_id": destinationID}); err != nil {
		return err
	}
	return tx.Commit()
}

// MoveProduct reasigna un producto a otra categoría.
func (s *Service) MoveProduct(ctx context.Context, productID, categoryID string) error {
	if strings.TrimSpace(categoryID) == "" {
		return FieldErrors{"category_id": "Selecciona una categoría de destino."}
	}
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	sku, err := s.productForUpdate(ctx, tx, productID)
	if err != nil {
		return err
	}
	if _, err := getCategoryTx(ctx, tx, categoryID); err != nil {
		return FieldErrors{"category_id": "La categoría de destino no existe."}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE products SET category_id = ?, updated_at = ? WHERE id = ?`,
		categoryID, formatTime(nowUTC()), productID); err != nil {
		return err
	}
	if err := insertAudit(ctx, tx, "product", productID, "move",
		map[string]string{"sku": sku}, map[string]string{"category_id": categoryID}); err != nil {
		return err
	}
	return tx.Commit()
}

// AddCompatible vincula dos productos en ambos sentidos.
func (s *Service) AddCompatible(ctx context.Context, productID, otherID string) error {
	if productID == otherID {
		return domain.ErrSelfReference
	}
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := s.productForUpdate(ctx, tx, productID); err != nil {
		return err
	}
	if _, err := s.productForUpdate(ctx, tx, otherID); err != nil {
		return FieldErrors{"compatible_id": "El producto compatible no existe."}
	}
	now := formatTime(nowUTC())
	for _, pair := range [][2]string{{productID, otherID}, {otherID, productID}} {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO compatibility (product_id, compatible_product_id, kind, created_at)
			VALUES (?, ?, 'compatible', ?)
			ON CONFLICT(product_id, compatible_product_id) DO NOTHING`,
			pair[0], pair[1], now); err != nil {
			return err
		}
	}
	if err := insertAudit(ctx, tx, "product", productID, "compatibility_add", nil, map[string]string{"compatible_id": otherID}); err != nil {
		return err
	}
	return tx.Commit()
}

// RemoveCompatible elimina el vínculo en ambos sentidos.
func (s *Service) RemoveCompatible(ctx context.Context, productID, otherID string) error {
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := s.productForUpdate(ctx, tx, productID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM compatibility WHERE (product_id = ? AND compatible_product_id = ?)
		   OR (product_id = ? AND compatible_product_id = ?)`,
		productID, otherID, otherID, productID); err != nil {
		return err
	}
	if err := insertAudit(ctx, tx, "product", productID, "compatibility_remove", map[string]string{"compatible_id": otherID}, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// findOrCreateCategoryTx reutiliza la categoría si ya existe en ese nivel.
func findOrCreateCategoryTx(ctx context.Context, tx *sql.Tx, parentID *string, name string) (string, error) {
	parentKey := ""
	if parentID != nil {
		parentKey = *parentID
	}
	var existing string
	err := tx.QueryRowContext(ctx,
		`SELECT id FROM categories WHERE IFNULL(parent_id, '') = ? AND name = ? COLLATE NOCASE`,
		parentKey, name).Scan(&existing)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	var sortOrder int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sort_order), 0) + 1 FROM categories WHERE IFNULL(parent_id, '') = ?`,
		parentKey).Scan(&sortOrder); err != nil {
		return "", err
	}
	id := domain.NewID("cat")
	now := formatTime(nowUTC())
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO categories (id, parent_id, name, sort_order, is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, ?, ?)`, id, parentID, name, sortOrder, now, now); err != nil {
		return "", err
	}
	return id, nil
}

func getCategoryTx(ctx context.Context, tx *sql.Tx, id string) (domain.Category, error) {
	var (
		c        domain.Category
		parent   sql.NullString
		isActive int
	)
	err := tx.QueryRowContext(ctx,
		`SELECT id, parent_id, name, sort_order, is_active FROM categories WHERE id = ?`, id).
		Scan(&c.ID, &parent, &c.Name, &c.SortOrder, &isActive)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Category{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Category{}, err
	}
	if parent.Valid {
		pid := parent.String
		c.ParentID = &pid
	}
	c.IsActive = isActive != 0
	return c, nil
}

// subtreeTx devuelve los IDs del subárbol ordenados de hijos a raíz.
func subtreeTx(ctx context.Context, tx *sql.Tx, rootID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		WITH RECURSIVE tree(id, depth) AS (
			SELECT id, 0 FROM categories WHERE id = ?
			UNION ALL
			SELECT c.id, t.depth + 1 FROM categories c JOIN tree t ON c.parent_id = t.id
		)
		SELECT id, depth FROM tree ORDER BY depth DESC`, rootID)
	if err != nil {
		return nil, fmt.Errorf("recorrer subárbol: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var (
			id    string
			depth int
		)
		if err := rows.Scan(&id, &depth); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
