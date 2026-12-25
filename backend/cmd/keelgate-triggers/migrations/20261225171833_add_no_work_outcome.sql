-- +goose Up
-- +goose StatementBegin
-- The outcome of a schedule whose command found no work.
ALTER TABLE trigger_delivery_runs DROP CONSTRAINT trigger_delivery_runs_status_check;
ALTER TABLE trigger_delivery_runs ADD CONSTRAINT trigger_delivery_runs_status_check
    CHECK (status IN ('dispatched', 'joined', 'unrouted', 'failed', 'filtered', 'denied', 'superseded', 'dropped', 'paused', 'cancelled', 'sent', 'repeated', 'no_work'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE trigger_delivery_runs DROP CONSTRAINT trigger_delivery_runs_status_check;
ALTER TABLE trigger_delivery_runs ADD CONSTRAINT trigger_delivery_runs_status_check
    CHECK (status IN ('dispatched', 'joined', 'unrouted', 'failed', 'filtered', 'denied', 'superseded', 'dropped', 'paused', 'cancelled', 'sent', 'repeated')) NOT VALID;
-- +goose StatementEnd
