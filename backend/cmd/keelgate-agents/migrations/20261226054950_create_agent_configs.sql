-- +goose Up
-- +goose StatementBegin
-- The configuration behind each digest of runs.agent_config, once for each. A run from before this table has a digest
-- without a row.
CREATE TABLE agent_configs (
    tenant_id     TEXT        NOT NULL,
    digest        TEXT        NOT NULL,
    config        JSONB       NOT NULL,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, digest)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE agent_configs;
-- +goose StatementEnd
