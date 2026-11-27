-- 0005_receipt_progress.sql — progreso en vivo del análisis de recibos.
-- stage: queued | requesting | retrying | parsing | done
-- active_model: modelo que se está probando en este momento.
-- progress: 0..100 para la barra de carga de la UI.

ALTER TABLE receipt_imports ADD COLUMN stage TEXT NOT NULL DEFAULT 'done';
ALTER TABLE receipt_imports ADD COLUMN active_model TEXT NOT NULL DEFAULT '';
ALTER TABLE receipt_imports ADD COLUMN progress INTEGER NOT NULL DEFAULT 100;
