-- +goose Up
-- +goose StatementBegin
-- The nightly tidying of a tenant's memories. No row means off.
CREATE TABLE memory_dream_settings (
    tenant_id   TEXT          PRIMARY KEY,
    enabled     BOOLEAN       NOT NULL,
    model       TEXT          NOT NULL,
    -- The hour of the day in UTC from which it may run.
    hour        INTEGER       NOT NULL CHECK (hour BETWEEN 0 AND 23),
    limit_usd   NUMERIC(12,4) NOT NULL,
    updated_by  TEXT          NOT NULL,
    updated_at  TIMESTAMPTZ   NOT NULL DEFAULT now()
);

-- One night each. It exists from its start, so that two processes do not begin the same night.
CREATE TABLE memory_dreams (
    id          TEXT          PRIMARY KEY,
    tenant_id   TEXT          NOT NULL,
    night       DATE          NOT NULL,
    state       TEXT          NOT NULL DEFAULT 'running' CHECK (state IN ('running', 'done', 'failed')),
    model       TEXT          NOT NULL,
    owners      INTEGER       NOT NULL DEFAULT 0,
    proposals   INTEGER       NOT NULL DEFAULT 0,
    dropped     INTEGER       NOT NULL DEFAULT 0,
    cost_usd    NUMERIC(12,6) NOT NULL DEFAULT 0,
    message     TEXT          NOT NULL DEFAULT '',
    started_at  TIMESTAMPTZ   NOT NULL DEFAULT now(),
    ended_at    TIMESTAMPTZ,
    CONSTRAINT memory_dreams_night_key UNIQUE (tenant_id, night)
);

-- When the tidying last looked at the notes of an agent or a repository. One that a night did not reach is first in the next.
CREATE TABLE memory_dream_owners (
    tenant_id     TEXT        NOT NULL,
    agent_type_id TEXT        NOT NULL DEFAULT '',
    repository    TEXT        NOT NULL DEFAULT '',
    looked_at     TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, agent_type_id, repository)
);

-- The notes that a proposal stands for, and the versions of them that it was written from. They retire when a person
-- accepts it.
ALTER TABLE memories ADD COLUMN replaces JSONB NOT NULL DEFAULT '[]', ADD COLUMN replaces_versions JSONB NOT NULL DEFAULT '{}';
-- Why the tidying thinks that a note in use should retire. A person decides.
ALTER TABLE memories ADD COLUMN advice TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE memories DROP COLUMN advice, DROP COLUMN replaces_versions, DROP COLUMN replaces;
DROP TABLE memory_dream_owners;
DROP TABLE memory_dreams;
DROP TABLE memory_dream_settings;
-- +goose StatementEnd
