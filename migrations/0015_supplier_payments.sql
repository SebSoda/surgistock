-- 0015_supplier_payments.sql — costo total y pagos a proveedores.
--
-- Cada importación confirmada es una factura de compra con un costo total.
-- El pago al proveedor puede ser parcial o total y admite un comprobante.
-- Las facturas históricas quedan "por conciliar": no se asume que estén
-- pagadas ni pendientes, el usuario las revisa desde la ficha del proveedor.

ALTER TABLE receipt_imports ADD COLUMN lines_total_usd_cents INTEGER;
ALTER TABLE receipt_imports ADD COLUMN payable_total_usd_cents INTEGER;
ALTER TABLE receipt_imports ADD COLUMN paid_usd_cents INTEGER NOT NULL DEFAULT 0;
ALTER TABLE receipt_imports ADD COLUMN payment_status TEXT NOT NULL DEFAULT 'pendiente'
    CHECK (payment_status IN ('pendiente', 'parcial', 'pagado', 'por_conciliar'));

CREATE TABLE supplier_payments (
    id                   TEXT PRIMARY KEY,
    import_id            TEXT NOT NULL REFERENCES receipt_imports(id) ON DELETE CASCADE,
    amount_cents         INTEGER NOT NULL CHECK (amount_cents > 0),
    currency             TEXT NOT NULL DEFAULT 'USD',
    exchange_rate_micros INTEGER,
    amount_usd_cents     INTEGER NOT NULL CHECK (amount_usd_cents > 0),
    method               TEXT NOT NULL DEFAULT '',
    reference            TEXT NOT NULL DEFAULT '',
    receipt_filename     TEXT NOT NULL DEFAULT '',
    receipt_mime         TEXT NOT NULL DEFAULT '',
    paid_at              TEXT NOT NULL,
    created_at           TEXT NOT NULL,
    user_id              TEXT
);

CREATE INDEX idx_supplier_payments_import ON supplier_payments(import_id, paid_at);
CREATE INDEX idx_supplier_payments_date ON supplier_payments(paid_at);

-- Costo de las líneas efectivamente importadas.
UPDATE receipt_imports
SET lines_total_usd_cents = (
    SELECT COALESCE(SUM(COALESCE(i.line_total_usd_cents, 0)), 0)
    FROM receipt_import_items i
    WHERE i.import_id = receipt_imports.id AND i.status = 'importado'
);

-- El monto a pagar es el total de la factura; si no existe, la suma de líneas.
UPDATE receipt_imports
SET payable_total_usd_cents = COALESCE(NULLIF(total_usd_cents, 0), lines_total_usd_cents, 0);

-- Las facturas históricas confirmadas quedan pendientes de conciliación.
UPDATE receipt_imports
SET payment_status = 'por_conciliar'
WHERE status = 'confirmado' AND COALESCE(payable_total_usd_cents, 0) > 0;

-- Si una factura histórica no tiene monto, no hay nada que conciliar.
UPDATE receipt_imports
SET payment_status = 'pagado', paid_usd_cents = 0
WHERE status = 'confirmado' AND COALESCE(payable_total_usd_cents, 0) = 0;
