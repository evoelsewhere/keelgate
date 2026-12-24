-- +goose Up
-- +goose StatementBegin
-- The repositories a tenant imports agents, environments and triggers from. ceiling holds the scopes of the person who
-- approved the import, which its items may not exceed. items holds what the last apply did with each item. busy_until is
-- the end of the lease of the writer that applies the import now.
CREATE TABLE repository_imports (
    id               UUID        PRIMARY KEY,
    tenant_id        TEXT        NOT NULL,
    name             TEXT        NOT NULL,
    connection       TEXT        NOT NULL,
    repository       TEXT        NOT NULL,
    branch           TEXT        NOT NULL DEFAULT '',
    follow           BOOLEAN     NOT NULL,
    start_disabled   BOOLEAN     NOT NULL,
    ceiling          TEXT[]      NOT NULL,
    approved_by      TEXT        NOT NULL,
    approved_by_name TEXT        NOT NULL DEFAULT '',
    approved_at      TIMESTAMPTZ NOT NULL,
    commit           TEXT        NOT NULL DEFAULT '',
    fingerprint      TEXT        NOT NULL DEFAULT '',
    settled          BOOLEAN     NOT NULL DEFAULT FALSE,
    items            JSONB       NOT NULL DEFAULT '[]',
    error            TEXT        NOT NULL DEFAULT '',
    checked_at       TIMESTAMPTZ,
    applied_at       TIMESTAMPTZ,
    next_check_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    busy_until       TIMESTAMPTZ,
    version          BIGINT      NOT NULL DEFAULT 1,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX repository_imports_repository_key ON repository_imports (tenant_id, lower(repository));
CREATE INDEX repository_imports_due_idx ON repository_imports (next_check_at) WHERE follow OR NOT settled;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE repository_imports;
-- +goose StatementEnd
