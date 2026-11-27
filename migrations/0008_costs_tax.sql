-- 0008_costs_tax.sql — costos por lote, snapshot en movimientos y IVA.
--
-- El costo de compra vive en el producto y en cada lote; el precio de venta es
-- independiente. Los movimientos guardan una foto del costo/precio para poder
-- reconstruir el margen histórico aunque la ficha cambie después.

CREATE TABLE tax_kinds (
    code            TEXT PRIMARY KEY,
    label           TEXT NOT NULL,
    rate_bp         INTEGER NOT NULL DEFAULT 0 CHECK (rate_bp >= 0),
    requires_decree INTEGER NOT NULL DEFAULT 0,
    legend          TEXT NOT NULL DEFAULT '',
    is_active       INTEGER NOT NULL DEFAULT 1
);

INSERT INTO tax_kinds (code, label, rate_bp, requires_decree, legend) VALUES
    ('gravado',   'Gravado 16%', 1600, 0, ''),
    ('exento',    'Exento',         0, 0, 'E'),
    ('exonerado', 'Exonerado',      0, 1, 'E');

ALTER TABLE products ADD COLUMN tax_kind TEXT NOT NULL DEFAULT 'gravado';
ALTER TABLE products ADD COLUMN tax_note TEXT NOT NULL DEFAULT '';

CREATE INDEX idx_products_tax_kind ON products(tax_kind);

ALTER TABLE lots ADD COLUMN unit_cost_usd_cents INTEGER
    CHECK (unit_cost_usd_cents IS NULL OR unit_cost_usd_cents >= 0);

ALTER TABLE stock_movements ADD COLUMN unit_cost_usd_cents INTEGER;
ALTER TABLE stock_movements ADD COLUMN unit_price_usd_cents INTEGER;

-- Tasa congelada del recibo para convertir importes en moneda local a USD.
ALTER TABLE receipt_imports ADD COLUMN exchange_rate_micros INTEGER;

INSERT OR IGNORE INTO settings (key, value, updated_at) VALUES
    ('iva_rate_bp',         '1600',  strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('prices_include_tax',  'false', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('igtf_agent_enabled',  'false', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('igtf_rate_bp',        '300',   strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));
