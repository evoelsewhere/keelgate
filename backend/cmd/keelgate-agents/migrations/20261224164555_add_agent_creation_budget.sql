-- +goose Up
-- +goose StatementBegin
-- The budget an agent was created with, kept until its grant holds it and the agent is active.
-- NULL is none, or an agent past its creation.
ALTER TABLE agent_types ADD COLUMN creation_budget JSONB;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE agent_types DROP COLUMN creation_budget;
-- +goose StatementEnd
