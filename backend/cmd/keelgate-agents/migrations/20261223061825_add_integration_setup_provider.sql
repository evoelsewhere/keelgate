-- +goose Up
-- +goose StatementBegin
-- The provider of an unfinished setup.
-- The setups that exist are GitHub's.
ALTER TABLE integration_setups ADD COLUMN provider TEXT NOT NULL DEFAULT 'github';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE integration_setups DROP COLUMN provider;
-- +goose StatementEnd
