-- +goose Up
-- +goose StatementBegin
-- Whether a trigger runs a delivery again, once, when the platform cut its run off, and the lost runs it did that for.
ALTER TABLE triggers ADD COLUMN run_again_on_loss BOOLEAN NOT NULL DEFAULT false;
CREATE TABLE trigger_lost_runs (
    run_id      TEXT        PRIMARY KEY,
    tenant_id   TEXT        NOT NULL,
    trigger_id  TEXT        NOT NULL,
    delivery_id TEXT        NOT NULL REFERENCES trigger_deliveries(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX trigger_lost_runs_delivery_idx ON trigger_lost_runs (delivery_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE trigger_lost_runs;
ALTER TABLE triggers DROP COLUMN run_again_on_loss;
-- +goose StatementEnd
