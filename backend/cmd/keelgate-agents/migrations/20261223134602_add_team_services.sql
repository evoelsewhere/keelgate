-- +goose Up
-- +goose StatementBegin
-- The services of a team's own, which an environment names as custom/<name>
-- (docs/adr/2026-12-23-environment-software-and-sizes.md, D10).
CREATE TABLE team_services (
    tenant_id          TEXT        NOT NULL,
    name               TEXT        NOT NULL,
    spec               JSONB       NOT NULL,
    digest             TEXT        NOT NULL,
    sealed_credentials TEXT        NOT NULL DEFAULT '',
    registry_host      TEXT        NOT NULL,
    version            BIGINT      NOT NULL DEFAULT 1,
    created_by         TEXT        NOT NULL,
    updated_by         TEXT        NOT NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    download_error     TEXT        NOT NULL DEFAULT '',
    download_failed_at TIMESTAMPTZ,
    PRIMARY KEY (tenant_id, name)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE team_services;
-- +goose StatementEnd
