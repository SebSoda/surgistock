package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"surgistock/internal/domain"
	"surgistock/internal/store"
)

// Suppliers devuelve el directorio con facturas y productos contados.
func (s *Service) Suppliers(ctx context.Context) ([]domain.SupplierSummary, error) {
	return s.st.ListSuppliers(ctx)
}

// Supplier carga un proveedor del directorio.
func (s *Service) Supplier(ctx context.Context, id string) (domain.Supplier, error) {
	sup, err := s.st.GetSupplier(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Supplier{}, domain.ErrNotFound
	}
	return sup, err
}

// SupplierProducts devuelve los productos comprados a un proveedor.
func (s *Service) SupplierProducts(ctx context.Context, supplierID string) ([]domain.SupplierProduct, error) {
	return s.st.ListSupplierProducts(ctx, supplierID)
}

// CreateSupplier crea un proveedor desde el directorio.
func (s *Service) CreateSupplier(ctx context.Context, name, taxID, contact string) (domain.Supplier, error) {
	name, taxID, contact, err := validateSupplier(name, taxID, contact)
	if err != nil {
		return domain.Supplier{}, err
	}
	if _, err := s.st.SupplierByName(ctx, name); err == nil {
		return domain.Supplier{}, FieldErrors{"name": "Ya existe un proveedor con ese nombre."}
	} else if !errors.Is(err, store.ErrNotFound) {
		return domain.Supplier{}, err
	}
	sup := domain.Supplier{
		ID:        domain.NewID("sup"),
		Name:      name,
		TaxID:     taxID,
		Contact:   contact,
		CreatedAt: nowUTC(),
	}
	if err := s.st.CreateSupplier(ctx, sup); err != nil {
		return domain.Supplier{}, err
	}
	if err := s.auditRow(ctx, "supplier", sup.ID, "create", nil, map[string]string{
		"name": name, "tax_id": taxID,
	}); err != nil {
		return sup, err
	}
	s.log.Info("proveedor creado desde el directorio", "proveedor", sup.ID, "nombre", name)
	return sup, nil
}

// UpdateSupplier actualiza nombre, RIF y contacto del proveedor.
func (s *Service) UpdateSupplier(ctx context.Context, id, name, taxID, contact string) (domain.Supplier, error) {
	name, taxID, contact, err := validateSupplier(name, taxID, contact)
	if err != nil {
		return domain.Supplier{}, err
	}
	current, err := s.Supplier(ctx, id)
	if err != nil {
		return domain.Supplier{}, err
	}
	other, err := s.st.SupplierByName(ctx, name)
	if err == nil && other.ID != id {
		return domain.Supplier{}, FieldErrors{"name": "Ya existe otro proveedor con ese nombre."}
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return domain.Supplier{}, err
	}
	updated := current
	updated.Name = name
	updated.TaxID = taxID
	updated.Contact = contact
	if err := s.st.UpdateSupplier(ctx, updated); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return domain.Supplier{}, domain.ErrNotFound
		}
		return domain.Supplier{}, err
	}
	if err := s.auditRow(ctx, "supplier", id, "update",
		map[string]string{"name": current.Name, "tax_id": current.TaxID, "contact": current.Contact},
		map[string]string{"name": updated.Name, "tax_id": updated.TaxID, "contact": updated.Contact}); err != nil {
		return updated, err
	}
	s.log.Info("proveedor actualizado", "proveedor", id, "nombre", name)
	return updated, nil
}

func validateSupplier(name, taxID, contact string) (string, string, string, error) {
	name = strings.TrimSpace(name)
	taxID = strings.TrimSpace(taxID)
	contact = strings.TrimSpace(contact)
	errs := FieldErrors{}
	if name == "" {
		errs["name"] = "El nombre del proveedor es obligatorio."
	}
	if len(name) > 160 {
		errs["name"] = "El nombre no puede superar 160 caracteres."
	}
	if len(taxID) > 60 {
		errs["tax_id"] = "El RIF no puede superar 60 caracteres."
	}
	if len(contact) > 240 {
		errs["contact"] = "El contacto no puede superar 240 caracteres."
	}
	if len(errs) > 0 {
		return name, taxID, contact, errs
	}
	return name, taxID, contact, nil
}

// EnsureSupplier devuelve el proveedor con ese nombre (sin distinguir
// mayúsculas) o lo crea si aún no existe. Completa tax_id/contact si el
// registro existente los tenía vacíos y la factura aporta datos.
func (s *Service) EnsureSupplier(ctx context.Context, name, taxID, contact string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", FieldErrors{"vendor": "El nombre del proveedor es obligatorio."}
	}
	taxID = strings.TrimSpace(taxID)
	contact = strings.TrimSpace(contact)

	var id, currentTax, currentContact string
	err := s.st.DB().QueryRowContext(ctx,
		`SELECT id, tax_id, contact FROM suppliers WHERE name = ? COLLATE NOCASE`, name).
		Scan(&id, &currentTax, &currentContact)
	if err == nil {
		newTax, newContact := currentTax, currentContact
		if newTax == "" {
			newTax = taxID
		}
		if newContact == "" {
			newContact = contact
		}
		if newTax != currentTax || newContact != currentContact {
			if _, err := s.st.DB().ExecContext(ctx,
				`UPDATE suppliers SET tax_id = ?, contact = ? WHERE id = ?`,
				newTax, newContact, id); err != nil {
				return "", fmt.Errorf("actualizar proveedor: %w", err)
			}
		}
		return id, nil
	}
	if err != sql.ErrNoRows {
		return "", fmt.Errorf("buscar proveedor: %w", err)
	}

	id = domain.NewID("sup")
	if _, err := s.st.DB().ExecContext(ctx, `
		INSERT INTO suppliers (id, name, contact, tax_id, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		id, name, contact, taxID, formatTime(nowUTC())); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			if getErr := s.st.DB().QueryRowContext(ctx,
				`SELECT id FROM suppliers WHERE name = ? COLLATE NOCASE`, name).Scan(&id); getErr != nil {
				return "", fmt.Errorf("buscar proveedor: %w", getErr)
			}
			return id, nil
		}
		return "", fmt.Errorf("crear proveedor: %w", err)
	}
	if err := s.auditRow(ctx, "supplier", id, "create", nil, map[string]string{
		"name": name, "tax_id": taxID,
	}); err != nil {
		return id, err
	}
	s.log.Info("proveedor creado", "proveedor", id, "nombre", name)
	return id, nil
}

// linkProductSupplier registra o actualiza el vínculo producto ↔ proveedor con
// el código que usa el proveedor y el último precio de compra en USD.
func (s *Service) linkProductSupplier(ctx context.Context, productID, supplierID, ref string, priceCents *int64) error {
	productID = strings.TrimSpace(productID)
	supplierID = strings.TrimSpace(supplierID)
	if productID == "" || supplierID == "" {
		return nil
	}
	ref = strings.TrimSpace(ref)
	now := formatTime(nowUTC())

	var existingRef string
	var existingPrice sql.NullInt64
	err := s.st.DB().QueryRowContext(ctx, `
		SELECT supplier_ref, last_unit_price_usd_cents
		FROM product_suppliers WHERE product_id = ? AND supplier_id = ?`,
		productID, supplierID).Scan(&existingRef, &existingPrice)
	if err == sql.ErrNoRows {
		_, err = s.st.DB().ExecContext(ctx, `
			INSERT INTO product_suppliers
				(product_id, supplier_id, supplier_ref, last_unit_price_usd_cents,
				 last_purchase_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			productID, supplierID, ref, priceCents, now, now, now)
		if err != nil {
			return fmt.Errorf("vincular proveedor: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("buscar vínculo de proveedor: %w", err)
	}

	// Un código de proveedor vacío no borra el ya conocido.
	newRef := existingRef
	if ref != "" {
		newRef = ref
	}
	newPrice := priceCents
	if newPrice == nil && existingPrice.Valid {
		v := existingPrice.Int64
		newPrice = &v
	}
	if _, err := s.st.DB().ExecContext(ctx, `
		UPDATE product_suppliers
		SET supplier_ref = ?, last_unit_price_usd_cents = ?, last_purchase_at = ?, updated_at = ?
		WHERE product_id = ? AND supplier_id = ?`,
		newRef, newPrice, now, now, productID, supplierID); err != nil {
		return fmt.Errorf("actualizar vínculo de proveedor: %w", err)
	}
	return nil
}

// UpdateProductFromReceipt actualiza COSTO y notas de una ficha existente.
// Nunca toca el precio de venta: el precio de compra de la factura no es el
// precio al paciente. Tampoco toca SKU, nombre ni categoría.
func (s *Service) UpdateProductFromReceipt(ctx context.Context, productID string, costCents *int64, notes string) error {
	productID = strings.TrimSpace(productID)
	if productID == "" {
		return domain.ErrNotFound
	}
	notes = strings.TrimSpace(notes)

	var beforeCost sql.NullInt64
	var beforeNotes string
	err := s.st.DB().QueryRowContext(ctx,
		`SELECT cost_usd_cents, notes FROM products WHERE id = ? AND deleted_at IS NULL`, productID).
		Scan(&beforeCost, &beforeNotes)
	if err == sql.ErrNoRows {
		return domain.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("leer producto: %w", err)
	}

	before := map[string]any{"cost_usd_cents": nullInt64Value(beforeCost), "notes": beforeNotes}

	newCost := costCents
	if newCost == nil && beforeCost.Valid {
		v := beforeCost.Int64
		newCost = &v
	}
	newNotes := beforeNotes
	if notes != "" {
		if beforeNotes == "" {
			newNotes = notes
		} else if !strings.Contains(beforeNotes, notes) {
			newNotes = beforeNotes + " · " + notes
		}
	}

	if _, err := s.st.DB().ExecContext(ctx, `
		UPDATE products SET cost_usd_cents = ?, notes = ?, updated_at = ?
		WHERE id = ? AND deleted_at IS NULL`,
		newCost, newNotes, formatTime(nowUTC()), productID); err != nil {
		return fmt.Errorf("actualizar producto: %w", err)
	}
	if err := s.auditRow(ctx, "product", productID, "update_cost_from_receipt", before, map[string]any{
		"cost_usd_cents": newCost, "notes": newNotes,
	}); err != nil {
		return err
	}
	return nil
}

func nullInt64Value(v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}
