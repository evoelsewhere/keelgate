-- +goose Up
-- +goose StatementBegin
-- When the engine may kill an instance that drains, so a restarted keelgate-agents gives it the time that is left.
-- NULL on an instance that does not drain.
ALTER TABLE runtime_instances ADD COLUMN drain_until TIMESTAMPTZ;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runtime_instances DROP COLUMN drain_until;
-- +goose StatementEnd
