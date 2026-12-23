-- +goose Up
-- +goose StatementBegin
-- The reasoning efforts a model takes (docs/adr/2026-12-23-reasoning-effort.md). NULL is a row the
-- price source never described; an empty array is a model that takes none.
ALTER TABLE model_pricing
    ADD COLUMN IF NOT EXISTS reasoning_efforts TEXT[];
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE model_pricing
    DROP COLUMN IF EXISTS reasoning_efforts;
-- +goose StatementEnd
