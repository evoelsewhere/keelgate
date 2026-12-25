-- +goose Up
-- +goose StatementBegin
-- A queued run stands in line from line_at, or from its creation while that is NULL. A person who moves a run to the
-- front exchanges these times among the tenant's queued runs. times_passed counts the moved runs that passed it.
ALTER TABLE runs ADD COLUMN line_at TIMESTAMPTZ, ADD COLUMN times_passed INTEGER NOT NULL DEFAULT 0;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN times_passed, DROP COLUMN line_at;
-- +goose StatementEnd
