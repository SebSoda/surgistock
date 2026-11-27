-- 0004_receipt_model.sql — trazabilidad del modelo Gemini usado.
-- model: modelo que finalmente respondió ("" si ninguno).
-- attempts: JSON con cada intento (modelo, resultado, código, motivo, duración).

ALTER TABLE receipt_imports ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE receipt_imports ADD COLUMN attempts TEXT NOT NULL DEFAULT '[]';
