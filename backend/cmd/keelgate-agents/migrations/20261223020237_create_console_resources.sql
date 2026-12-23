-- +goose Up
-- +goose StatementBegin
-- The resources created in the console, one row per resource of any kind, and the GitHub App setups that are not
-- finished (docs/adr/2026-12-23-console-setup.md, section 5). Credentials are sealed; the key is not in the database.
CREATE TABLE console_resources (
    id                    UUID        PRIMARY KEY,
    tenant_id             TEXT        NOT NULL,
    kind                  TEXT        NOT NULL,
    name                  TEXT        NOT NULL,
    spec                  JSONB       NOT NULL,
    details               JSONB       NOT NULL DEFAULT '{}',
    sealed_credentials    JSONB       NOT NULL,
    version               BIGINT      NOT NULL DEFAULT 1,
    credential_updated_at TIMESTAMPTZ NOT NULL,
    created_by            TEXT        NOT NULL,
    updated_by            TEXT        NOT NULL,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, kind, name)
);

CREATE TABLE integration_setups (
    id                 UUID        PRIMARY KEY,
    tenant_id          TEXT        NOT NULL,
    principal_id       TEXT        NOT NULL,
    name               TEXT        NOT NULL,
    organization       TEXT        NOT NULL,
    state_hash         TEXT        NOT NULL,
    app                JSONB,
    sealed_credentials JSONB,
    expires_at         TIMESTAMPTZ NOT NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, name)
);

CREATE INDEX integration_setups_expires_at ON integration_setups (expires_at);
CREATE UNIQUE INDEX integration_setups_state_hash ON integration_setups (state_hash) WHERE state_hash <> '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE integration_setups;
DROP TABLE console_resources;
-- +goose StatementEnd
