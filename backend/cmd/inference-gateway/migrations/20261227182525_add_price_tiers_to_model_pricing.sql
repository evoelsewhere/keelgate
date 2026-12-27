-- +goose Up
-- +goose StatementBegin
-- The synced prices of a request whose prompt is longer than a number of
-- tokens, as a JSON array. NULL is a model with one price for any prompt.
ALTER TABLE model_pricing
    ADD COLUMN IF NOT EXISTS synced_price_tiers JSONB;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE model_pricing
    DROP COLUMN IF EXISTS synced_price_tiers;
-- +goose StatementEnd
