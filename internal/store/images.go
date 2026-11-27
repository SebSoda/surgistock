package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"surgistock/internal/domain"
)

// ListImagesByProduct devuelve las imágenes del producto ordenadas por
// (primaria primero, luego sort_order, luego antigüedad).
func (s *Store) ListImagesByProduct(ctx context.Context, productID string) ([]domain.ProductImage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, product_id, filename, is_primary, sort_order, created_at
		FROM product_images
		WHERE product_id = ?
		ORDER BY is_primary DESC, sort_order ASC, created_at ASC, rowid ASC`, productID)
	if err != nil {
		return nil, fmt.Errorf("listar imágenes: %w", err)
	}
	defer rows.Close()

	var out []domain.ProductImage
	for rows.Next() {
		img, err := scanImage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	return out, rows.Err()
}

// GetImage busca una imagen por ID de imagen y de producto.
func (s *Store) GetImage(ctx context.Context, productID, imageID string) (domain.ProductImage, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, product_id, filename, is_primary, sort_order, created_at
		FROM product_images WHERE id = ? AND product_id = ?`, imageID, productID)
	img, err := scanImage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProductImage{}, ErrNotFound
	}
	return img, err
}

// CountImagesByProduct cuenta las imágenes de un producto.
func (s *Store) CountImagesByProduct(ctx context.Context, productID string) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM product_images WHERE product_id = ?`, productID).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

func scanImage(row ScanRow) (domain.ProductImage, error) {
	var (
		img     domain.ProductImage
		primary int
		created string
	)
	if err := row.Scan(&img.ID, &img.ProductID, &img.Filename, &primary, &img.SortOrder, &created); err != nil {
		return domain.ProductImage{}, err
	}
	img.IsPrimary = primary != 0
	img.CreatedAt = parseTime(created)
	return img, nil
}
