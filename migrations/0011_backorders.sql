-- 0011_backorders.sql — fechas de operación, bajo pedido y tipo de línea.
--
-- Los documentos pueden incluir líneas que no están disponibles al momento de
-- facturar. Esas líneas se marcan como "bajo pedido": se facturan, pero el
-- inventario solo se descuenta cuando el producto se recibe y se entrega.
-- Nunca se permite stock negativo.

ALTER TABLE documents ADD COLUMN operation_date TEXT;
ALTER TABLE documents ADD COLUMN backorder_eta TEXT;

ALTER TABLE document_lines ADD COLUMN item_kind TEXT NOT NULL DEFAULT 'product';
ALTER TABLE document_lines ADD COLUMN fulfillment TEXT NOT NULL DEFAULT 'stock';

-- Las líneas históricas sin producto eran servicios o líneas libres.
UPDATE document_lines SET item_kind = 'service' WHERE product_id IS NULL;

CREATE TABLE document_backorders (
    id                 TEXT PRIMARY KEY,
    document_id        TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    document_line_id   TEXT NOT NULL REFERENCES document_lines(id) ON DELETE CASCADE,
    product_id         TEXT NOT NULL REFERENCES products(id),
    quantity           INTEGER NOT NULL CHECK (quantity > 0),
    fulfilled_quantity INTEGER NOT NULL DEFAULT 0,
    expected_at        TEXT,
    status             TEXT NOT NULL DEFAULT 'pendiente'
        CHECK (status IN ('pendiente', 'cumplido', 'anulado')),
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);

CREATE INDEX idx_backorders_document ON document_backorders(document_id, status);
CREATE INDEX idx_backorders_product ON document_backorders(product_id, status);
CREATE INDEX idx_backorders_pending ON document_backorders(status, expected_at);
