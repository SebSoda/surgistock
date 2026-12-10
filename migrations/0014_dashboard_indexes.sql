-- 0014_dashboard_indexes.sql — índices para el panel de control.
--
-- El panel agrega movimientos por fecha y tipo para el gráfico y la tabla de
-- actividad reciente. Estos índices mantienen las consultas ágiles incluso
-- cuando el libro mayor crece; son idempotentes para bases ya migradas.

CREATE INDEX IF NOT EXISTS idx_movements_created_type
    ON stock_movements(created_at, type);

CREATE INDEX IF NOT EXISTS idx_backorders_pending_units
    ON document_backorders(status, document_id);
