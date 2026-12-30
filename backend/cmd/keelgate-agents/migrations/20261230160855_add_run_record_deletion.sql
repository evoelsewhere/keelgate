-- +goose Up
-- +goose StatementBegin
-- When the messages and events of an ended run were deleted, and after how many days: the platform setting of that moment.
ALTER TABLE runs
    ADD COLUMN record_deleted_at TIMESTAMPTZ,
    ADD COLUMN record_kept_days  INTEGER;
-- The ended runs that still have their record, for the sweep that deletes the oldest first.
CREATE INDEX idx_runs_record_kept ON runs (completed_at)
    WHERE completed_at IS NOT NULL AND record_deleted_at IS NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX idx_runs_record_kept;
ALTER TABLE runs DROP COLUMN record_kept_days, DROP COLUMN record_deleted_at;
-- +goose StatementEnd
