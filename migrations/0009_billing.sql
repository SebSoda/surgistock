-- 0009_billing.sql — clientes, documentos internos, pagos y libros.
--
-- Los documentos nacen "no fiscales": guardan correlativo interno y, cuando
-- exista imprenta digital o máquina fiscal, número de control y sello. Nunca
-- se edita un documento emitido: se corrige con nota de crédito.

CREATE TABLE customers (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    kind       TEXT NOT NULL DEFAULT 'paciente'
        CHECK (kind IN ('paciente', 'clinica', 'aseguradora')),
    tax_id     TEXT NOT NULL DEFAULT '',
    email      TEXT NOT NULL DEFAULT '',
    phone      TEXT NOT NULL DEFAULT '',
    address    TEXT NOT NULL DEFAULT '',
    notes      TEXT NOT NULL DEFAULT '',
    is_active  INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_customers_name ON customers(name COLLATE NOCASE);

CREATE TABLE document_series (
    id                 TEXT PRIMARY KEY,
    code               TEXT NOT NULL UNIQUE,
    doc_type           TEXT NOT NULL,
    prefix             TEXT NOT NULL,
    next_number        INTEGER NOT NULL DEFAULT 1000,
    fiscal_provider    TEXT NOT NULL DEFAULT '',
    fiscal_control_from TEXT NOT NULL DEFAULT '',
    fiscal_control_to   TEXT NOT NULL DEFAULT '',
    is_active          INTEGER NOT NULL DEFAULT 1
);

INSERT INTO document_series (id, code, doc_type, prefix, next_number) VALUES
    ('ser-pre', 'PRE', 'presupuesto',  'PRE', 1000),
    ('ser-ne',  'NE',  'nota_entrega', 'NE',  1000),
    ('ser-fac', 'FAC', 'factura',      'FAC', 1000),
    ('ser-nc',  'NC',  'nota_credito', 'NC',  1000);

CREATE TABLE documents (
    id                  TEXT PRIMARY KEY,
    series_id           TEXT NOT NULL REFERENCES document_series(id),
    doc_type            TEXT NOT NULL
        CHECK (doc_type IN ('presupuesto', 'nota_entrega', 'factura', 'nota_credito')),
    status              TEXT NOT NULL DEFAULT 'borrador'
        CHECK (status IN ('borrador', 'emitida', 'pagada', 'anulada')),
    customer_id         TEXT REFERENCES customers(id) ON DELETE SET NULL,
    customer_name       TEXT NOT NULL DEFAULT '',
    customer_tax_id     TEXT NOT NULL DEFAULT '',
    customer_address    TEXT NOT NULL DEFAULT '',
    origin_id           TEXT REFERENCES documents(id) ON DELETE SET NULL,
    internal_number     TEXT NOT NULL UNIQUE,
    fiscal_control      TEXT NOT NULL DEFAULT '',
    fiscal_status       TEXT NOT NULL DEFAULT 'no_fiscal',
    currency            TEXT NOT NULL DEFAULT 'USD',
    exchange_rate_micros INTEGER,
    prices_include_tax  INTEGER NOT NULL DEFAULT 0,
    subtotal_net_usd_cents INTEGER NOT NULL DEFAULT 0,
    tax_usd_cents       INTEGER NOT NULL DEFAULT 0,
    total_usd_cents     INTEGER NOT NULL DEFAULT 0,
    total_ves_cents     INTEGER,
    balance_usd_cents   INTEGER NOT NULL DEFAULT 0,
    notes               TEXT NOT NULL DEFAULT '',
    snapshot_json       TEXT NOT NULL DEFAULT '',
    issued_at           TEXT,
    created_at          TEXT NOT NULL,
    updated_at          TEXT NOT NULL
);

CREATE INDEX idx_documents_type ON documents(doc_type, status, created_at DESC);
CREATE INDEX idx_documents_customer ON documents(customer_id, created_at DESC);

CREATE TABLE document_lines (
    id                       TEXT PRIMARY KEY,
    document_id              TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    product_id               TEXT REFERENCES products(id) ON DELETE SET NULL,
    description              TEXT NOT NULL,
    quantity                 INTEGER NOT NULL CHECK (quantity > 0),
    unit_price_usd_cents     INTEGER NOT NULL CHECK (unit_price_usd_cents >= 0),
    discount_usd_cents       INTEGER NOT NULL DEFAULT 0,
    line_net_usd_cents       INTEGER NOT NULL DEFAULT 0,
    tax_kind                 TEXT NOT NULL DEFAULT 'gravado',
    tax_rate_bp              INTEGER NOT NULL DEFAULT 0,
    tax_note                 TEXT NOT NULL DEFAULT '',
    tax_usd_cents            INTEGER NOT NULL DEFAULT 0,
    line_total_usd_cents     INTEGER NOT NULL DEFAULT 0,
    cost_snapshot_usd_cents  INTEGER,
    sort_order               INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_document_lines_doc ON document_lines(document_id, sort_order);

CREATE TABLE document_relations (
    origin_id     TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    target_id     TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    relation_type TEXT NOT NULL DEFAULT 'nota_credito',
    created_at    TEXT NOT NULL,
    PRIMARY KEY (origin_id, target_id, relation_type)
);

CREATE TABLE payments (
    id                   TEXT PRIMARY KEY,
    document_id          TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    method               TEXT NOT NULL,
    currency             TEXT NOT NULL DEFAULT 'USD',
    amount_cents         INTEGER NOT NULL CHECK (amount_cents > 0),
    exchange_rate_micros INTEGER,
    igtf_rate_bp         INTEGER NOT NULL DEFAULT 0,
    igtf_ves_cents       INTEGER NOT NULL DEFAULT 0,
    reference            TEXT NOT NULL DEFAULT '',
    paid_at              TEXT NOT NULL,
    created_at           TEXT NOT NULL
);

CREATE INDEX idx_payments_document ON payments(document_id, paid_at DESC);

CREATE TABLE fiscal_events (
    id          TEXT PRIMARY KEY,
    document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    provider    TEXT NOT NULL,
    action      TEXT NOT NULL,
    request     TEXT NOT NULL DEFAULT '',
    response    TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);

CREATE INDEX idx_fiscal_events_document ON fiscal_events(document_id, created_at DESC);

-- Trazabilidad directa: qué documento generó cada movimiento de stock.
ALTER TABLE stock_movements ADD COLUMN document_id TEXT;
CREATE INDEX idx_movements_document ON stock_movements(document_id);
