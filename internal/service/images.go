package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"surgistock/internal/domain"
)

// MaxImagesPerProduct límite de fotografías por producto.
const MaxImagesPerProduct = 6

// AddProductImage registra los metadatos de una imagen ya guardada en disco.
// La primera imagen del producto se marca automáticamente como principal.
func (s *Service) AddProductImage(ctx context.Context, productID, filename string) (domain.ProductImage, error) {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return domain.ProductImage{}, FieldErrors{"filename": "Nombre de archivo vacío."}
	}
	if !strings.HasPrefix(filename, "img_") || strings.ContainsAny(filename, `/\`) {
		return domain.ProductImage{}, FieldErrors{"filename": "Nombre de archivo no válido."}
	}

	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return domain.ProductImage{}, err
	}
	defer tx.Rollback()

	if _, err := s.productForUpdate(ctx, tx, productID); err != nil {
		return domain.ProductImage{}, err
	}

	var count int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM product_images WHERE product_id = ?`, productID).Scan(&count); err != nil {
		return domain.ProductImage{}, err
	}
	if count >= MaxImagesPerProduct {
		return domain.ProductImage{}, FieldErrors{"image": fmt.Sprintf(
			"El producto ya tiene el máximo de %d imágenes.", MaxImagesPerProduct)}
	}

	primary := count == 0
	id := domain.NewID("img")
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO product_images (id, product_id, filename, is_primary, sort_order, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		id, productID, filename, boolToInt(primary), count, formatTime(nowUTC())); err != nil {
		return domain.ProductImage{}, fmt.Errorf("registrar imagen: %w", err)
	}
	if err := insertAudit(ctx, tx, "product", productID, "image_add", nil,
		map[string]string{"image_id": id, "filename": filename}); err != nil {
		return domain.ProductImage{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.ProductImage{}, err
	}
	return s.st.GetImage(ctx, productID, id)
}

// DeleteImage elimina los metadatos de una imagen y devuelve el nombre de
// archivo para que la capa HTTP borre el binario de disco. Si se elimina la
// imagen principal, promociona a la primera restante.
func (s *Service) DeleteImage(ctx context.Context, productID, imageID string) (string, error) {
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	if _, err := s.productForUpdate(ctx, tx, productID); err != nil {
		return "", err
	}
	img, err := getImageTx(ctx, tx, productID, imageID)
	if err != nil {
		return "", err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM product_images WHERE id = ?`, imageID); err != nil {
		return "", fmt.Errorf("eliminar imagen: %w", err)
	}
	if img.IsPrimary {
		var nextID string
		err := tx.QueryRowContext(ctx, `
			SELECT id FROM product_images WHERE product_id = ?
			ORDER BY sort_order ASC, created_at ASC, rowid ASC LIMIT 1`, productID).Scan(&nextID)
		if err == nil {
			if _, err := tx.ExecContext(ctx,
				`UPDATE product_images SET is_primary = 1 WHERE id = ?`, nextID); err != nil {
				return "", err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	if err := insertAudit(ctx, tx, "product", productID, "image_delete",
		map[string]string{"image_id": imageID, "filename": img.Filename}, nil); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return img.Filename, nil
}

// ListImages expone las imágenes de un producto para las plantillas.
func (s *Service) ListImages(ctx context.Context, productID string) ([]domain.ProductImage, error) {
	return s.st.ListImagesByProduct(ctx, productID)
}

// SetPrimaryImage marca una de las imágenes anexadas como foto de perfil.
// La primera imagen que se sube ya queda principal automáticamente; este
// método permite cambiarla cuando el producto tiene varias.
func (s *Service) SetPrimaryImage(ctx context.Context, productID, imageID string) error {
	tx, err := s.st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := s.productForUpdate(ctx, tx, productID); err != nil {
		return err
	}
	img, err := getImageTx(ctx, tx, productID, imageID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE product_images SET is_primary = 0 WHERE product_id = ?`, productID); err != nil {
		return fmt.Errorf("actualizar foto de perfil: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE product_images SET is_primary = 1 WHERE id = ? AND product_id = ?`, imageID, productID); err != nil {
		return fmt.Errorf("actualizar foto de perfil: %w", err)
	}
	if err := insertAudit(ctx, tx, "product", productID, "image_primary", nil,
		map[string]string{"image_id": imageID, "filename": img.Filename}); err != nil {
		return err
	}
	return tx.Commit()
}

// getImageTx busca una imagen dentro de la transacción (con MaxOpenConns(1)
// toda lectura durante una tx activa debe usar la misma conexión).
func getImageTx(ctx context.Context, tx *sql.Tx, productID, imageID string) (domain.ProductImage, error) {
	var (
		img     domain.ProductImage
		primary int
		created string
	)
	err := tx.QueryRowContext(ctx, `
		SELECT id, product_id, filename, is_primary, sort_order, created_at
		FROM product_images WHERE id = ? AND product_id = ?`, imageID, productID).
		Scan(&img.ID, &img.ProductID, &img.Filename, &primary, &img.SortOrder, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProductImage{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.ProductImage{}, err
	}
	img.IsPrimary = primary != 0
	img.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return img, nil
}
