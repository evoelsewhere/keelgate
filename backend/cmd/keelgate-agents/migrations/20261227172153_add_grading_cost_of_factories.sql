-- +goose Up
-- +goose StatementBegin
-- What the questions of a case cost, a part of cost_usd. Their usage names no run, so nothing else ties it to the agent.
ALTER TABLE eval_results ADD COLUMN questions_usd NUMERIC(12,6) NOT NULL DEFAULT 0;
-- Serves what the grades of a month cost, for the monthly limit of a factory.
CREATE INDEX idx_grades_cost ON grades (tenant_id, graded_at) WHERE cost_usd > 0;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX idx_grades_cost;
ALTER TABLE eval_results DROP COLUMN questions_usd;
-- +goose StatementEnd
