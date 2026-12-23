-- +goose Up
-- +goose StatementBegin
-- Whether people may choose the model and effort of an agent's runs, and what the
-- starter of a run chose (docs/adr/2026-12-23-chat-composer.md, Decision 4).
-- model_choice is 'model' or 'effort'. NULL is a run on the agent's own settings,
-- whose model_id the scheduler fills.
ALTER TABLE agent_types ADD COLUMN run_model_choice TEXT NOT NULL DEFAULT 'allowed';
ALTER TABLE runs ADD COLUMN model_choice TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN model_choice;
ALTER TABLE agent_types DROP COLUMN run_model_choice;
-- +goose StatementEnd
