-- +goose Up
-- +goose StatementBegin
-- The notes in use of the agent when the comparison began, id and version, and whether a run starts with each. Both versions
-- get the same ones. The comparisons before this column ran without notes.
ALTER TABLE eval_trials ADD COLUMN memories JSONB NOT NULL DEFAULT '[]';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE eval_trials DROP COLUMN memories;
-- +goose StatementEnd
