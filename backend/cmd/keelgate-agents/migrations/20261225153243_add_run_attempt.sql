-- +goose Up
-- +goose StatementBegin
-- 1 for the run a delivery starts, and 2 for the one that runs it again after the platform lost the first.
ALTER TABLE runs ADD COLUMN attempt SMALLINT NOT NULL DEFAULT 1;
ALTER TABLE runs DROP CONSTRAINT runs_trigger_delivery_key;
ALTER TABLE runs ADD CONSTRAINT runs_trigger_delivery_key UNIQUE (tenant_id, trigger_id, delivery_id, agent_type_id, attempt);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP CONSTRAINT runs_trigger_delivery_key;
ALTER TABLE runs ADD CONSTRAINT runs_trigger_delivery_key UNIQUE (tenant_id, trigger_id, delivery_id, agent_type_id);
ALTER TABLE runs DROP COLUMN attempt;
-- +goose StatementEnd
