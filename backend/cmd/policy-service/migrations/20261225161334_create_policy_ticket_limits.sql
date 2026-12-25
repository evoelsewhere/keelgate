-- +goose Up
-- +goose StatementBegin
-- What all runs of one ticket may cost together before triggers start no more of them. A tenant without a row has no
-- limit. keelgate-agents reads it when a trigger starts a run.
CREATE TABLE policy_ticket_limits (
    tenant_id TEXT PRIMARY KEY,
    limit_usd NUMERIC(18,10) NOT NULL CHECK (limit_usd > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    source TEXT NOT NULL DEFAULT 'api' CHECK (source IN ('api', 'declared'))
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE policy_ticket_limits;
-- +goose StatementEnd
