-- +goose Up
-- +goose StatementBegin
-- When the alert of a waiting row last sent another message. The row keeps its place in the queue
-- (enqueued_at), and a full backlog evicts by this time, so an alert that goes on is not the first to go.
ALTER TABLE trigger_pending_deliveries ADD COLUMN repeated_at TIMESTAMP WITH TIME ZONE;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE trigger_pending_deliveries DROP COLUMN IF EXISTS repeated_at;
-- +goose StatementEnd
