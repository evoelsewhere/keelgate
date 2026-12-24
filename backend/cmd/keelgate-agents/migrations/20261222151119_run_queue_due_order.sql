-- +goose Up
-- +goose StatementBegin
-- The claim takes pending runs in the order they became due.
DROP INDEX IF EXISTS idx_runs_pending;
CREATE INDEX idx_runs_pending ON runs (not_before, created_at) WHERE state = 'pending';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_runs_pending;
CREATE INDEX idx_runs_pending ON runs (created_at) WHERE state = 'pending';
-- +goose StatementEnd
