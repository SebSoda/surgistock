-- 0013_suppliers_directory.sql — directorio de proveedores vinculado a facturas.
-- Cada importación guarda el proveedor como relación directa para poder mostrar
-- sus facturas y productos sin depender del texto libre del comprobante.
-- El relleno inicial empareja por nombre los registros que ya existían.

ALTER TABLE receipt_imports ADD COLUMN supplier_id TEXT
    REFERENCES suppliers(id) ON DELETE SET NULL;

CREATE INDEX idx_receipt_imports_supplier
    ON receipt_imports(supplier_id, created_at DESC);

UPDATE receipt_imports
SET supplier_id = (
    SELECT s.id FROM suppliers s
    WHERE s.name = receipt_imports.vendor
    LIMIT 1
)
WHERE supplier_id IS NULL AND TRIM(vendor) <> '';
