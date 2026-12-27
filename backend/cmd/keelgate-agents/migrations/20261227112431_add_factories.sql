-- +goose Up
-- +goose StatementBegin
-- The factories that no repository holds. One that comes from a repository is its row in repository_imports: when the
-- repository is disconnected, a row with the same id takes its place here. flow is that of keelgate.yml, NULL for none.
CREATE TABLE factories (
    id          UUID        PRIMARY KEY,
    tenant_id   TEXT        NOT NULL,
    name        TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    flow        JSONB,
    created_by  TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX factories_tenant_idx ON factories (tenant_id);

-- The factory of an agent that no import holds. The resource_uid of an imported one names its import, which is its
-- factory whatever stands here. NULL, and a factory that is gone, is General, the factory of all others.
ALTER TABLE agent_types ADD COLUMN factory_id TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE agent_types DROP COLUMN factory_id;
DROP TABLE factories;
-- +goose StatementEnd
