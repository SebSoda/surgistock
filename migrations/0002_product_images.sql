-- 0002_product_images.sql — fotografías de producto.
-- Los archivos binarios viven en disco (directorio de subidas); aquí solo
-- metadatos. filename se genera en servidor (img_<random>.<ext>), nunca se
-- deriva del input del usuario.

CREATE TABLE product_images (
    id         TEXT PRIMARY KEY,
    product_id TEXT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    filename   TEXT NOT NULL UNIQUE,
    is_primary INTEGER NOT NULL DEFAULT 0,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE INDEX idx_images_product ON product_images(product_id, is_primary DESC, sort_order);
