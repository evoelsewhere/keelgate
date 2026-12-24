-- +goose Up
-- +goose StatementBegin
-- The Integration that owns a declared source, and who caused a delivery.
ALTER TABLE webhook_sources ADD COLUMN integration TEXT;
ALTER TABLE trigger_deliveries
    ADD COLUMN sender_external_id TEXT,
    ADD COLUMN sender_name TEXT,
    ADD COLUMN sender_user_id TEXT,
    ADD COLUMN sender_match TEXT CHECK (sender_match IN ('link', 'email', 'none'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE trigger_deliveries
    DROP COLUMN IF EXISTS sender_external_id,
    DROP COLUMN IF EXISTS sender_name,
    DROP COLUMN IF EXISTS sender_user_id,
    DROP COLUMN IF EXISTS sender_match;
ALTER TABLE webhook_sources DROP COLUMN IF EXISTS integration;
-- +goose StatementEnd
