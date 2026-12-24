-- +goose Up
-- +goose StatementBegin
-- The provider of the integration whose sender started a run, for the message header.
ALTER TABLE runs ADD COLUMN sender_provider TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN IF EXISTS sender_provider;
-- +goose StatementEnd
