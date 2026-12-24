-- +goose Up
-- +goose StatementBegin
-- The attempts to start a run that failed for a reason a retry could cure. A run that reaches the scheduler's
-- budget of them fails.
ALTER TABLE runs ADD COLUMN start_failures INTEGER NOT NULL DEFAULT 0;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN start_failures;
-- +goose StatementEnd
