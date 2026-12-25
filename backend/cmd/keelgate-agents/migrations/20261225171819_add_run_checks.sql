-- +goose Up
-- +goose StatementBegin
-- A command that runs in a run's sandbox before its agent starts, and how far it is. message is the run's first message,
-- recorded when the command found work. beat_at says when the process that runs it last vouched for it.
CREATE TABLE run_checks (
    run_id          TEXT        PRIMARY KEY REFERENCES runs(id) ON DELETE CASCADE,
    command         TEXT        NOT NULL,
    timeout_seconds INTEGER     NOT NULL DEFAULT 0,
    state           TEXT        NOT NULL CHECK (state IN ('waiting', 'running', 'work', 'no_work', 'failed')),
    message         JSONB       NOT NULL,
    beat_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX run_checks_open_idx ON run_checks (state, beat_at) WHERE state IN ('running', 'no_work');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE run_checks;
-- +goose StatementEnd
