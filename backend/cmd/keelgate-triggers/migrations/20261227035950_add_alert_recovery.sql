-- +goose Up
-- alert_starts marks a waiting message of an alert whose trigger follows the alert to its end. true starts a run when
-- the alert has none open, false only tells the open one. NULL is any other fire. coalesce_key holds the alert's key.
-- +goose StatementBegin
ALTER TABLE trigger_pending_deliveries ADD COLUMN alert_starts BOOLEAN;
-- +goose StatementEnd

-- The runs of an alert are found by its key.
-- +goose StatementBegin
CREATE INDEX idx_trigger_delivery_keys_key ON trigger_delivery_keys (trigger_id, coalesce_key)
    WHERE coalesce_key IS NOT NULL;
-- +goose StatementEnd

-- alert_over records the end of an alert that no run had to be told of.
-- +goose StatementBegin
ALTER TABLE trigger_delivery_runs DROP CONSTRAINT trigger_delivery_runs_status_check;
ALTER TABLE trigger_delivery_runs ADD CONSTRAINT trigger_delivery_runs_status_check
    CHECK (status IN ('dispatched', 'joined', 'unrouted', 'failed', 'filtered', 'denied', 'superseded', 'dropped', 'paused', 'cancelled', 'sent', 'repeated', 'no_work', 'over_limit', 'alert_over'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE trigger_delivery_runs DROP CONSTRAINT trigger_delivery_runs_status_check;
ALTER TABLE trigger_delivery_runs ADD CONSTRAINT trigger_delivery_runs_status_check
    CHECK (status IN ('dispatched', 'joined', 'unrouted', 'failed', 'filtered', 'denied', 'superseded', 'dropped', 'paused', 'cancelled', 'sent', 'repeated', 'no_work', 'over_limit')) NOT VALID;
-- +goose StatementEnd

-- +goose StatementBegin
DROP INDEX IF EXISTS idx_trigger_delivery_keys_key;
-- +goose StatementEnd

-- +goose StatementBegin
ALTER TABLE trigger_pending_deliveries DROP COLUMN IF EXISTS alert_starts;
-- +goose StatementEnd
