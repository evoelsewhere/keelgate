-- +goose Up
-- +goose StatementBegin
-- The model a run's session was started with. The agent's grant keeps it until the run ends.
ALTER TABLE runs ADD COLUMN model_id TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN model_id;
-- +goose StatementEnd
