-- +goose Up
-- +goose StatementBegin
-- The reasoning effort of an agent, and the one each run started with
-- (docs/adr/2026-12-23-reasoning-effort.md). Empty is the model's default.
ALTER TABLE agent_types ADD COLUMN reasoning_effort TEXT NOT NULL DEFAULT '';
ALTER TABLE runs ADD COLUMN reasoning_effort TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN reasoning_effort;
ALTER TABLE agent_types DROP COLUMN reasoning_effort;
-- +goose StatementEnd
