-- +goose Up
-- +goose StatementBegin
-- The last outcome of each setup script, keyed by what may stand in for what, what each run's sandbox got of it, and
-- what removed sandboxes used (docs/adr/2026-12-23-environment-software-and-sizes.md, D8 and D9).
CREATE TABLE environment_setups (
    tenant_id      TEXT        NOT NULL,
    key            TEXT        NOT NULL,
    environment_id TEXT        NOT NULL,
    agent_type_id  TEXT        NOT NULL,
    run_id         TEXT        NOT NULL,
    delegated      BOOLEAN     NOT NULL DEFAULT false,
    status         TEXT        NOT NULL,
    exit_code      INTEGER     NOT NULL DEFAULT 0,
    output         TEXT        NOT NULL DEFAULT '',
    duration_ms    BIGINT      NOT NULL DEFAULT 0,
    size_bytes     BIGINT      NOT NULL DEFAULT 0,
    ran_at         TIMESTAMPTZ NOT NULL,
    used_at        TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, key)
);
CREATE INDEX environment_setups_environment_idx ON environment_setups (tenant_id, environment_id);

CREATE TABLE run_setups (
    run_id       TEXT        PRIMARY KEY,
    tenant_id    TEXT        NOT NULL,
    container_id TEXT        NOT NULL,
    running      BOOLEAN     NOT NULL,
    note         TEXT        NOT NULL DEFAULT '',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE sandbox_usage (
    container_id   TEXT        PRIMARY KEY,
    tenant_id      TEXT        NOT NULL,
    environment_id TEXT        NOT NULL,
    run_id         TEXT        NOT NULL,
    peak_bytes     BIGINT      NOT NULL,
    limit_bytes    BIGINT      NOT NULL,
    cpu_ms         BIGINT      NOT NULL,
    oom            BOOLEAN     NOT NULL,
    ran_seconds    BIGINT      NOT NULL,
    services       JSONB       NOT NULL DEFAULT '[]'::jsonb,
    recorded_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX sandbox_usage_environment_idx ON sandbox_usage (tenant_id, environment_id, recorded_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE sandbox_usage;
DROP TABLE run_setups;
DROP TABLE environment_setups;
-- +goose StatementEnd
