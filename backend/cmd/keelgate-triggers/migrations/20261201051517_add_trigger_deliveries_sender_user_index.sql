-- +goose Up
-- +goose StatementBegin
-- Serves the delivery list's sender_user filter in its page order.
CREATE INDEX idx_trigger_deliveries_tenant_sender_user
    ON trigger_deliveries (tenant_id, sender_user_id, received_at DESC, id DESC)
    WHERE sender_user_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_trigger_deliveries_tenant_sender_user;
-- +goose StatementEnd
