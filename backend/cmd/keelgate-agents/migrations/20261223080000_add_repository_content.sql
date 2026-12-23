-- +goose Up
-- +goose StatementBegin
-- Whether an agent's runs use what their repositories bring. NULL takes the
-- tenant's default, which is on without a row
-- (docs/adr/2026-12-23-repository-content-in-a-run.md).
ALTER TABLE agent_types ADD COLUMN repository_content BOOLEAN;
CREATE TABLE agent_defaults (
    tenant_id          TEXT PRIMARY KEY,
    repository_content BOOLEAN NOT NULL DEFAULT TRUE,
    updated_by         TEXT NOT NULL DEFAULT '',
    updated_by_name    TEXT NOT NULL DEFAULT '',
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE agent_defaults;
ALTER TABLE agent_types DROP COLUMN repository_content;
-- +goose StatementEnd
