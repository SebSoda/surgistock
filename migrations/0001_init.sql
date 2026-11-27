-- 0001_init.sql — esquema base de SurgiStock (SQLite)
-- Dinero: enteros en centavos de USD. Fechas: texto RFC3339 en UTC.
-- Jerarquía: categories es un árbol (parent_id) de profundidad libre.

CREATE TABLE categories (
    id         TEXT PRIMARY KEY,
    parent_id  TEXT REFERENCES categories(id) ON DELETE RESTRICT,
    name       TEXT NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    is_active  INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_categories_sibling_name
    ON categories(IFNULL(parent_id, ''), name COLLATE NOCASE);

CREATE INDEX idx_categories_parent ON categories(parent_id);

CREATE TABLE products (
    id                    TEXT PRIMARY KEY,
    sku                   TEXT NOT NULL COLLATE NOCASE UNIQUE,
    name                  TEXT NOT NULL,
    category_id           TEXT NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
    notes                 TEXT NOT NULL DEFAULT '',
    price_usd_cents       INTEGER CHECK (price_usd_cents IS NULL OR price_usd_cents >= 0),
    cost_usd_cents        INTEGER CHECK (cost_usd_cents IS NULL OR cost_usd_cents >= 0),
    min_stock             INTEGER NOT NULL DEFAULT 1 CHECK (min_stock >= 0),
    reorder_point         INTEGER NOT NULL DEFAULT 2 CHECK (reorder_point >= 0),
    track_lots            INTEGER NOT NULL DEFAULT 0,
    requires_sterilization INTEGER NOT NULL DEFAULT 0,
    is_active             INTEGER NOT NULL DEFAULT 1,
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL,
    deleted_at            TEXT
);

CREATE INDEX idx_products_category ON products(category_id);
CREATE INDEX idx_products_active ON products(is_active, deleted_at);
CREATE INDEX idx_products_name ON products(name COLLATE NOCASE);

-- Correlativos de SKU por prefijo (EP-CO -> 1000, 1001, ...).
CREATE TABLE sku_sequences (
    prefix      TEXT PRIMARY KEY,
    last_number INTEGER NOT NULL
);

CREATE TABLE locations (
    id   TEXT PRIMARY KEY,
    name TEXT NOT NULL COLLATE NOCASE UNIQUE,
    kind TEXT NOT NULL DEFAULT 'almacen'
);

CREATE TABLE suppliers (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL COLLATE NOCASE UNIQUE,
    contact    TEXT NOT NULL DEFAULT '',
    tax_id     TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE lots (
    id                  TEXT PRIMARY KEY,
    product_id          TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    lot_code            TEXT NOT NULL,
    expires_at          TEXT,
    received_at         TEXT NOT NULL,
    supplier_id         TEXT REFERENCES suppliers(id) ON DELETE SET NULL,
    qty_received        INTEGER NOT NULL CHECK (qty_received >= 0),
    qty_remaining       INTEGER NOT NULL CHECK (qty_remaining >= 0),
    sterilization_cycle TEXT NOT NULL DEFAULT '',
    status              TEXT NOT NULL DEFAULT 'disponible'
        CHECK (status IN ('disponible', 'cuarentena', 'vencido', 'consumido', 'desechado')),
    created_at          TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_lots_product_code ON lots(product_id, lot_code COLLATE NOCASE);
CREATE INDEX idx_lots_expiry ON lots(expires_at);

-- Libro mayor inmutable: nunca se actualiza ni se borra.
CREATE TABLE stock_movements (
    id          TEXT PRIMARY KEY,
    product_id  TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    lot_id      TEXT REFERENCES lots(id) ON DELETE SET NULL,
    location_id TEXT REFERENCES locations(id) ON DELETE SET NULL,
    type        TEXT NOT NULL CHECK (type IN ('entrada', 'salida', 'ajuste', 'traslado', 'descarte')),
    quantity    INTEGER NOT NULL,
    reason      TEXT NOT NULL DEFAULT '',
    reference   TEXT NOT NULL DEFAULT '',
    user_id     TEXT,
    created_at  TEXT NOT NULL
);

CREATE INDEX idx_movements_product ON stock_movements(product_id, created_at DESC);

-- Saldo materializado, mantenido en la misma transacción que el movimiento.
CREATE TABLE stock_levels (
    product_id  TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    location_id TEXT NOT NULL REFERENCES locations(id) ON DELETE CASCADE,
    quantity    INTEGER NOT NULL DEFAULT 0 CHECK (quantity >= 0),
    PRIMARY KEY (product_id, location_id)
);

CREATE INDEX idx_stock_location ON stock_levels(location_id);

CREATE TABLE compatibility (
    product_id            TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    compatible_product_id TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    kind                  TEXT NOT NULL DEFAULT 'compatible',
    created_at            TEXT NOT NULL,
    PRIMARY KEY (product_id, compatible_product_id),
    CHECK (product_id <> compatible_product_id)
);

CREATE INDEX idx_compatibility_target ON compatibility(compatible_product_id);

CREATE TABLE exchange_rates (
    id           TEXT PRIMARY KEY,
    rate_micros  INTEGER NOT NULL CHECK (rate_micros > 0),
    effective_at TEXT NOT NULL,
    note         TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_rates_effective ON exchange_rates(effective_at DESC);

CREATE TABLE audit_log (
    id          TEXT PRIMARY KEY,
    entity      TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    action      TEXT NOT NULL,
    before_json TEXT,
    after_json  TEXT,
    user_id     TEXT,
    created_at  TEXT NOT NULL
);

CREATE INDEX idx_audit_entity ON audit_log(entity, entity_id, created_at DESC);

CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

-- Datos mínimos de operación.
INSERT INTO locations (id, name, kind) VALUES
    ('loc-central', 'Almacén Central', 'almacen'),
    ('loc-esterilizacion', 'Central de Esterilización', 'esterilizacion'),
    ('loc-quirofano', 'Quirófano', 'quirofano');

INSERT INTO settings (key, value, updated_at) VALUES
    ('currency_symbol', 'Bs.', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('usd_exchange_rate', '54.5', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    ('low_stock_threshold', '2', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'));

INSERT INTO exchange_rates (id, rate_micros, effective_at, note) VALUES
    ('rate-inicial', 54500000, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), 'Tasa inicial del sistema');
