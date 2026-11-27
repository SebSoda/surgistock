-- 0006_receipt_review.sql — factura digitalizada editable y revisión de duplicados.
-- La cabecera guarda los datos fiscales visibles en la imagen; los ítems guardan
-- el código de factura y la decisión de vincular a un producto existente.
-- link_action: '' = automático (vincular si hay coincidencia), new | existing.

ALTER TABLE receipt_imports ADD COLUMN invoice_number TEXT NOT NULL DEFAULT '';
ALTER TABLE receipt_imports ADD COLUMN vendor_tax_id TEXT NOT NULL DEFAULT '';
ALTER TABLE receipt_imports ADD COLUMN vendor_contact TEXT NOT NULL DEFAULT '';
ALTER TABLE receipt_imports ADD COLUMN currency TEXT NOT NULL DEFAULT 'USD';
ALTER TABLE receipt_imports ADD COLUMN subtotal_usd_cents INTEGER
    CHECK (subtotal_usd_cents IS NULL OR subtotal_usd_cents >= 0);
ALTER TABLE receipt_imports ADD COLUMN tax_usd_cents INTEGER
    CHECK (tax_usd_cents IS NULL OR tax_usd_cents >= 0);
ALTER TABLE receipt_imports ADD COLUMN total_usd_cents INTEGER
    CHECK (total_usd_cents IS NULL OR total_usd_cents >= 0);
ALTER TABLE receipt_imports ADD COLUMN notes TEXT NOT NULL DEFAULT '';
ALTER TABLE receipt_imports ADD COLUMN edited_at TEXT;

ALTER TABLE receipt_import_items ADD COLUMN item_code TEXT NOT NULL DEFAULT '';
ALTER TABLE receipt_import_items ADD COLUMN unit TEXT NOT NULL DEFAULT '';
ALTER TABLE receipt_import_items ADD COLUMN line_total_usd_cents INTEGER
    CHECK (line_total_usd_cents IS NULL OR line_total_usd_cents >= 0);
ALTER TABLE receipt_import_items ADD COLUMN link_action TEXT NOT NULL DEFAULT ''
    CHECK (link_action IN ('', 'new', 'existing'));
ALTER TABLE receipt_import_items ADD COLUMN link_product_id TEXT
    REFERENCES products(id) ON DELETE SET NULL;
ALTER TABLE receipt_import_items ADD COLUMN update_existing INTEGER NOT NULL DEFAULT 0;

CREATE INDEX idx_receipt_items_link ON receipt_import_items(link_product_id);

-- Vínculo duradero producto ↔ proveedor. Permite reconocer el mismo ítem en
-- futuras facturas por el código que usa el proveedor.
CREATE TABLE product_suppliers (
    product_id                TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    supplier_id               TEXT NOT NULL REFERENCES suppliers(id) ON DELETE CASCADE,
    supplier_ref              TEXT NOT NULL DEFAULT '',
    last_unit_price_usd_cents INTEGER
        CHECK (last_unit_price_usd_cents IS NULL OR last_unit_price_usd_cents >= 0),
    last_purchase_at          TEXT,
    created_at                TEXT NOT NULL,
    updated_at                TEXT NOT NULL,
    PRIMARY KEY (product_id, supplier_id)
);

CREATE INDEX idx_product_suppliers_ref
    ON product_suppliers(supplier_id, supplier_ref COLLATE NOCASE);
CREATE INDEX idx_product_suppliers_product ON product_suppliers(product_id);
