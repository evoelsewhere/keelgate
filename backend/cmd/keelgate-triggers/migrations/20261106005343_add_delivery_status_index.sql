-- +goose Up
-- Serves the status filter and the keyset ORDER BY together. id is left out: it
-- only breaks received_at ties, and this table is write-hot.
CREATE INDEX IF NOT EXISTS idx_trigger_deliveries_tenant_status
    ON trigger_deliveries (tenant_id, status, received_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_trigger_deliveries_tenant_status;
