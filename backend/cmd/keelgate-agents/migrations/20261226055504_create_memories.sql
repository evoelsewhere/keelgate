-- +goose Up
-- +goose StatementBegin
-- Notes that runs start with. A note belongs to one agent or to one repository, and nothing is deleted: a retired note
-- still shows on the runs that got it. Its text is in memory_versions, a row for each edit.
CREATE TABLE memories (
    id            TEXT        PRIMARY KEY,
    tenant_id     TEXT        NOT NULL,
    agent_type_id TEXT,
    -- host/owner/name in lower case.
    repository    TEXT,
    state         TEXT        NOT NULL CHECK (state IN ('proposed', 'active', 'retired', 'rejected')),
    version       INTEGER     NOT NULL DEFAULT 1,
    -- Where the note comes from, set by the platform: a person, a run whose cause is known, or a run that somebody
    -- outside of the tenant caused.
    trust         TEXT        NOT NULL CHECK (trust IN ('person', 'agent', 'outside')),
    run_id        TEXT,
    -- The nightly tidying that proposed the note.
    dream_id      TEXT,
    decided_by    TEXT,
    decided_at    TIMESTAMPTZ,
    expires_at    TIMESTAMPTZ NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT memories_owner_check CHECK ((agent_type_id IS NULL) <> (repository IS NULL)),
    CONSTRAINT memories_proposed_by_run_check CHECK (trust = 'person' OR run_id IS NOT NULL OR dream_id IS NOT NULL)
);
CREATE INDEX memories_agent_idx ON memories (tenant_id, agent_type_id, state) WHERE agent_type_id IS NOT NULL;
CREATE INDEX memories_repository_idx ON memories (tenant_id, repository, state) WHERE repository IS NOT NULL;
-- One proposal for each run.
CREATE UNIQUE INDEX memories_run_key ON memories (run_id) WHERE run_id IS NOT NULL;

CREATE TABLE memory_versions (
    memory_id  TEXT        NOT NULL REFERENCES memories(id) ON DELETE CASCADE,
    version    INTEGER     NOT NULL,
    text       TEXT        NOT NULL,
    reason     TEXT        NOT NULL DEFAULT '',
    sources    JSONB       NOT NULL DEFAULT '[]',
    author     TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (memory_id, version)
);

-- The notes a run got, in the version it got, and what it said about them.
CREATE TABLE run_memories (
    run_id    TEXT        NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    memory_id TEXT        NOT NULL REFERENCES memories(id) ON DELETE CASCADE,
    version   INTEGER     NOT NULL,
    given     TEXT        NOT NULL CHECK (given IN ('start', 'recall')),
    given_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    feedback  TEXT        CHECK (feedback IN ('helped', 'wrong')),
    feedback_reason TEXT  NOT NULL DEFAULT '',
    feedback_at TIMESTAMPTZ,
    -- Whether somebody outside of the tenant caused the run, so that its words are not the tenant's own.
    feedback_outside BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (run_id, memory_id)
);
CREATE INDEX run_memories_memory_idx ON run_memories (memory_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE run_memories;
DROP TABLE memory_versions;
DROP TABLE memories;
-- +goose StatementEnd
