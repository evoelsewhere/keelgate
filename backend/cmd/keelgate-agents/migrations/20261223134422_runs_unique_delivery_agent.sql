-- +goose Up
-- A routed trigger may start several agents for one delivery, each once.
-- +goose StatementBegin
ALTER TABLE runs DROP CONSTRAINT runs_trigger_delivery_key;
ALTER TABLE runs ADD CONSTRAINT runs_trigger_delivery_key UNIQUE (tenant_id, trigger_id, delivery_id, agent_type_id);
-- +goose StatementEnd

-- +goose Down
-- Fails while one delivery holds runs of two agents: Down never touches rows.
-- +goose StatementBegin
ALTER TABLE runs DROP CONSTRAINT runs_trigger_delivery_key;
ALTER TABLE runs ADD CONSTRAINT runs_trigger_delivery_key UNIQUE (tenant_id, trigger_id, delivery_id);
-- +goose StatementEnd
