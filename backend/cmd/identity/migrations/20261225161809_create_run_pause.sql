-- +goose Up
-- +goose StatementBegin
-- The pause of new runs, for the whole install. It has at most one row, and is on while ends_at lies ahead. keelgate-agents
-- reads it when it claims queued runs. The row stays after the end.
CREATE TABLE run_pause (
    id BOOLEAN DEFAULT TRUE NOT NULL,
    reason TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT run_pause_pkey PRIMARY KEY (id),
    CONSTRAINT run_pause_one_row CHECK (id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS run_pause;
-- +goose StatementEnd
