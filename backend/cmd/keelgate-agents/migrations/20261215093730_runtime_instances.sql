-- +goose Up
-- +goose StatementBegin
-- Every runtime container keelgate-agents runs and what it is bound to (docs/adr/2026-12-15-docker-runtime.md,
-- Decision 3). The enforcement proxy attributes a source address to a tenant, an agent type and a run by this table.
CREATE TABLE runtime_instances (
    -- The engine's container id.
    id            TEXT PRIMARY KEY,
    tenant_id     TEXT        NOT NULL,
    kind          TEXT        NOT NULL CHECK (kind IN ('pool', 'agent', 'sandbox')),
    -- Null for a pool instance.
    agent_type_id TEXT,
    -- Set for a sandbox.
    run_id        TEXT,
    -- The static address on the tenant network, recorded before the container starts.
    addr          INET        NOT NULL,
    state         TEXT        NOT NULL CHECK (state IN ('creating', 'ready', 'bound', 'draining', 'lost')),
    -- Bumped on every bind, so a cache of the row knows it is stale.
    generation    BIGINT      NOT NULL DEFAULT 1,
    -- The framework and model hash a bound instance was bound with. The scaler rolls an instance that differs.
    config_hash   TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A lost instance frees its address.
CREATE UNIQUE INDEX runtime_instances_addr_idx ON runtime_instances (tenant_id, addr) WHERE state <> 'lost';
CREATE INDEX runtime_instances_agent_idx ON runtime_instances (tenant_id, agent_type_id);
-- The bind takes the oldest ready pool instance of a tenant.
CREATE INDEX runtime_instances_pool_idx ON runtime_instances (tenant_id, created_at) WHERE kind = 'pool' AND state = 'ready';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE runtime_instances;
-- +goose StatementEnd
