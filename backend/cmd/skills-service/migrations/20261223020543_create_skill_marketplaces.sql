-- +goose Up
-- The Marketplaces made in the console (docs/adr/2026-12-23-console-skill-marketplaces.md).
-- Declared Marketplaces stay in the registry file `keelgate apply` writes.
CREATE TABLE skill_marketplaces (
    id          UUID PRIMARY KEY,
    tenant_id   TEXT NOT NULL,
    slug        TEXT NOT NULL,
    origin      TEXT NOT NULL CHECK (origin IN ('internal', 'external')),
    owner       TEXT NOT NULL,
    repo        TEXT NOT NULL,
    ref         TEXT NOT NULL DEFAULT '',
    integration TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, slug)
);

-- GitHub treats owner and repository names case-insensitively.
CREATE UNIQUE INDEX skill_marketplaces_repository ON skill_marketplaces (tenant_id, lower(owner), lower(repo));

-- +goose Down
DROP TABLE IF EXISTS skill_marketplaces;
