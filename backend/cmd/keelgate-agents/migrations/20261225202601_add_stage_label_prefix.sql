-- +goose Up
-- +goose StatementBegin
-- The labels of a ticket that start with this name its stage. Empty shows no stage.
ALTER TABLE agent_defaults ADD COLUMN stage_label_prefix TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE agent_defaults DROP COLUMN stage_label_prefix;
-- +goose StatementEnd
