-- 0003_receipt_imports.sql — bandeja de importación de recibos vía Gemini.
-- El JSON crudo de Gemini se conserva como evidencia; los ítems guardan el
-- product_id generado al confirmar (los IDs no dependen de categorías, así
-- que mover un producto de categoría jamás rompe el vínculo con su recibo).

CREATE TABLE receipt_imports (
    id            TEXT PRIMARY KEY,
    status        TEXT NOT NULL DEFAULT 'pendiente'
                  CHECK (status IN ('pendiente', 'confirmado', 'fallido')),
    vendor        TEXT NOT NULL DEFAULT '',
    receipt_date  TEXT,
    image_paths   TEXT NOT NULL DEFAULT '[]',
    raw_response  TEXT,
    error_message TEXT,
    product_count INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    confirmed_at  TEXT
);

CREATE INDEX idx_receipts_status ON receipt_imports(status, created_at DESC);

CREATE TABLE receipt_import_items (
    id                  TEXT PRIMARY KEY,
    import_id           TEXT NOT NULL REFERENCES receipt_imports(id) ON DELETE CASCADE,
    product_id          TEXT REFERENCES products(id) ON DELETE SET NULL,
    category_id         TEXT REFERENCES categories(id) ON DELETE SET NULL,
    name                TEXT NOT NULL,
    quantity            INTEGER NOT NULL DEFAULT 1 CHECK (quantity > 0),
    unit_price_usd_cents INTEGER CHECK (unit_price_usd_cents IS NULL OR unit_price_usd_cents > 0),
    notes               TEXT NOT NULL DEFAULT '',
    error_message       TEXT,
    status              TEXT NOT NULL DEFAULT 'pendiente'
                        CHECK (status IN ('pendiente', 'importado', 'descartado')),
    created_at          TEXT NOT NULL
);

CREATE INDEX idx_receipt_items_import ON receipt_import_items(import_id, status);
CREATE INDEX idx_receipt_items_product ON receipt_import_items(product_id);
