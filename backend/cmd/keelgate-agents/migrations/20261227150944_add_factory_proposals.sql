-- +goose Up
-- +goose StatementBegin
-- The open pull requests that change an agent or a trigger of a factory from a repository. A row goes once its pull request is
-- merged or closed.
CREATE TABLE factory_proposals (
    id             UUID        PRIMARY KEY,
    tenant_id      TEXT        NOT NULL,
    factory_id     UUID        NOT NULL,
    kind           TEXT        NOT NULL,
    name           TEXT        NOT NULL,
    title          TEXT        NOT NULL,
    number         INTEGER     NOT NULL,
    url            TEXT        NOT NULL,
    opened_by      TEXT        NOT NULL,
    opened_by_name TEXT        NOT NULL DEFAULT '',
    opened_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    next_check_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX factory_proposals_factory_idx ON factory_proposals (tenant_id, factory_id);
CREATE INDEX factory_proposals_due_idx ON factory_proposals (next_check_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE factory_proposals;
-- +goose StatementEnd
