-- +goose Up
-- Imported and uploaded skills (docs/adr/2026-12-23-skill-import-and-upload.md, section 1).
-- content_version is a hash over the skills, which names what the source serves.
CREATE TABLE skill_sources (
    id              UUID PRIMARY KEY,
    tenant_id       TEXT NOT NULL,
    slug            TEXT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('marketplace', 'repository', 'upload')),
    name            TEXT NOT NULL,
    origin          TEXT NOT NULL CHECK (origin IN ('internal', 'external')),
    owner           TEXT NOT NULL DEFAULT '',
    repo            TEXT NOT NULL DEFAULT '',
    folder          TEXT NOT NULL DEFAULT '',
    ref             TEXT NOT NULL DEFAULT '',
    integration     TEXT NOT NULL DEFAULT '',
    catalog         TEXT NOT NULL DEFAULT '',
    follow          BOOLEAN NOT NULL DEFAULT false,
    commit_sha      TEXT NOT NULL DEFAULT '',
    latest_sha      TEXT NOT NULL DEFAULT '',
    content_version TEXT NOT NULL DEFAULT '',
    checked_at      TIMESTAMPTZ,
    check_error     TEXT NOT NULL DEFAULT '',
    next_check_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    version         BIGINT NOT NULL DEFAULT 1,
    created_by      TEXT NOT NULL,
    created_by_name TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by      TEXT NOT NULL,
    updated_by_name TEXT NOT NULL DEFAULT '',
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (NOT follow OR origin = 'internal'),
    UNIQUE (tenant_id, slug)
);
CREATE INDEX skill_sources_due ON skill_sources (next_check_at) WHERE kind <> 'upload';

-- The plugins a source was imported from. A source without plugins has one row
-- that holds where its skills come from.
CREATE TABLE skill_source_plugins (
    source_id   UUID NOT NULL REFERENCES skill_sources (id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_plugin   BOOLEAN NOT NULL,
    whole       BOOLEAN NOT NULL,
    owner       TEXT NOT NULL DEFAULT '',
    repo        TEXT NOT NULL DEFAULT '',
    folder      TEXT NOT NULL DEFAULT '',
    ref         TEXT NOT NULL DEFAULT '',
    -- A pinned plugin moves only when its catalog does.
    pinned      BOOLEAN NOT NULL DEFAULT false,
    commit_sha  TEXT NOT NULL DEFAULT '',
    latest_sha  TEXT NOT NULL DEFAULT '',
    left_out    JSONB NOT NULL DEFAULT '[]',
    PRIMARY KEY (source_id, name)
);

-- One copy of a file per tenant, by its Git blob SHA.
CREATE TABLE skill_blobs (
    tenant_id TEXT NOT NULL,
    sha       TEXT NOT NULL,
    size      BIGINT NOT NULL,
    content   BYTEA NOT NULL,
    PRIMARY KEY (tenant_id, sha)
);

CREATE TABLE skill_source_skills (
    source_id       UUID NOT NULL REFERENCES skill_sources (id) ON DELETE CASCADE,
    path            TEXT NOT NULL,
    plugins         TEXT[] NOT NULL,
    name            TEXT NOT NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL,
    version         TEXT,
    tags            JSONB NOT NULL DEFAULT '[]',
    tools           JSONB NOT NULL DEFAULT '[]',
    manual_only     BOOLEAN NOT NULL DEFAULT false,
    body_start      INTEGER NOT NULL DEFAULT 0,
    repository      TEXT NOT NULL DEFAULT '',
    commit_sha      TEXT NOT NULL DEFAULT '',
    removed         BOOLEAN NOT NULL DEFAULT false,
    updated_by      TEXT NOT NULL,
    updated_by_name TEXT NOT NULL DEFAULT '',
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, path)
);

CREATE TABLE skill_source_files (
    source_id  UUID NOT NULL,
    path       TEXT NOT NULL,
    file       TEXT NOT NULL,
    tenant_id  TEXT NOT NULL,
    sha        TEXT NOT NULL,
    size       BIGINT NOT NULL,
    executable BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (source_id, path, file),
    FOREIGN KEY (source_id, path) REFERENCES skill_source_skills (source_id, path) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, sha) REFERENCES skill_blobs (tenant_id, sha)
);
CREATE INDEX skill_source_files_blob ON skill_source_files (tenant_id, sha);

-- A preview, for the person who started it, for one hour.
CREATE TABLE skill_drafts (
    id         UUID PRIMARY KEY,
    tenant_id  TEXT NOT NULL,
    created_by TEXT NOT NULL,
    data       JSONB NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX skill_drafts_expiry ON skill_drafts (expires_at);

CREATE TABLE skill_draft_blobs (
    draft_id UUID NOT NULL REFERENCES skill_drafts (id) ON DELETE CASCADE,
    sha      TEXT NOT NULL,
    content  BYTEA NOT NULL,
    PRIMARY KEY (draft_id, sha)
);

-- The plugin a bundle was made from, and whether someone has edited it since.
ALTER TABLE skill_bundles
    ADD COLUMN source_id UUID REFERENCES skill_sources (id) ON DELETE SET NULL,
    ADD COLUMN plugin    TEXT NOT NULL DEFAULT '',
    ADD COLUMN edited    BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE skill_bundles DROP COLUMN IF EXISTS source_id, DROP COLUMN IF EXISTS plugin, DROP COLUMN IF EXISTS edited;
DROP TABLE IF EXISTS skill_draft_blobs;
DROP TABLE IF EXISTS skill_drafts;
DROP TABLE IF EXISTS skill_source_files;
DROP TABLE IF EXISTS skill_source_skills;
DROP TABLE IF EXISTS skill_blobs;
DROP TABLE IF EXISTS skill_source_plugins;
DROP TABLE IF EXISTS skill_sources;
