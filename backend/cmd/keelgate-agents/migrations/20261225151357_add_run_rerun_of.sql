-- +goose Up
-- +goose StatementBegin
-- The failed run a run runs again. The index admits one open run for each, so two presses at once start one.
ALTER TABLE runs ADD COLUMN rerun_of TEXT;
CREATE UNIQUE INDEX runs_open_rerun_key ON runs (rerun_of)
    WHERE rerun_of IS NOT NULL AND state NOT IN ('completed', 'failed', 'budget_exhausted', 'terminated');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX runs_open_rerun_key;
ALTER TABLE runs DROP COLUMN rerun_of;
-- +goose StatementEnd
