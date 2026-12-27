-- +goose Up
-- +goose StatementBegin
-- The pull requests that put a factory of the console into a repository. When one is merged, the factory becomes an import with
-- the same id and the row goes. items names what the pull request holds, as "agents/po", which the import may take over. ceiling
-- holds the scopes of the person who opened it.
CREATE TABLE factory_exports (
    factory_id     UUID        PRIMARY KEY,
    tenant_id      TEXT        NOT NULL,
    connection     TEXT        NOT NULL,
    repository     TEXT        NOT NULL,
    branch         TEXT        NOT NULL,
    number         INTEGER     NOT NULL,
    url            TEXT        NOT NULL,
    state          TEXT        NOT NULL DEFAULT 'open',
    error          TEXT        NOT NULL DEFAULT '',
    items          TEXT[]      NOT NULL,
    ceiling        TEXT[]      NOT NULL,
    opened_by      TEXT        NOT NULL,
    opened_by_name TEXT        NOT NULL DEFAULT '',
    opened_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    next_check_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX factory_exports_due_idx ON factory_exports (next_check_at) WHERE state = 'open';
CREATE INDEX factory_exports_tenant_idx ON factory_exports (tenant_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE factory_exports;
-- +goose StatementEnd
