-- +goose Up
-- +goose StatementBegin
-- The scaler reads an agent's latest completed run to decide when its instances turn warm.
CREATE INDEX idx_runs_agent_completed ON runs (agent_type_id, completed_at DESC) WHERE completed_at IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_runs_agent_completed;
-- +goose StatementEnd
