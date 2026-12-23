-- +goose Up
-- Whole plugins and binary files (docs/adr/2026-12-23-catalogs-skills-and-plugins.md, section 3).
-- complete is false for a plugin imported before its files and parts were kept.
ALTER TABLE skill_source_plugins
    ADD COLUMN title           TEXT NOT NULL DEFAULT '',
    ADD COLUMN version         TEXT NOT NULL DEFAULT '',
    ADD COLUMN format          TEXT NOT NULL DEFAULT '',
    ADD COLUMN author_name     TEXT NOT NULL DEFAULT '',
    ADD COLUMN author_url      TEXT NOT NULL DEFAULT '',
    ADD COLUMN license         TEXT NOT NULL DEFAULT '',
    ADD COLUMN homepage        TEXT NOT NULL DEFAULT '',
    ADD COLUMN keywords        JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN manifest_path   TEXT NOT NULL DEFAULT '',
    ADD COLUMN manifest        TEXT NOT NULL DEFAULT '',
    ADD COLUMN readme          TEXT NOT NULL DEFAULT '',
    ADD COLUMN components      JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN omitted         JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN options         JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN dependencies    JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN network         JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN warnings        JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN complete        BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN updated_by      TEXT NOT NULL DEFAULT '',
    ADD COLUMN updated_by_name TEXT NOT NULL DEFAULT '',
    ADD COLUMN updated_at      TIMESTAMPTZ NOT NULL DEFAULT now();

ALTER TABLE skill_source_skills
    ADD COLUMN folder  TEXT NOT NULL DEFAULT '',
    ADD COLUMN omitted JSONB NOT NULL DEFAULT '[]';

ALTER TABLE skill_source_files ADD COLUMN is_binary BOOLEAN NOT NULL DEFAULT false;

-- Every file of a plugin, those of its skills included. Blobs are shared.
CREATE TABLE skill_source_plugin_files (
    source_id  UUID NOT NULL,
    plugin     TEXT NOT NULL,
    file       TEXT NOT NULL,
    tenant_id  TEXT NOT NULL,
    sha        TEXT NOT NULL,
    size       BIGINT NOT NULL,
    executable BOOLEAN NOT NULL DEFAULT false,
    is_binary  BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (source_id, plugin, file),
    FOREIGN KEY (source_id, plugin) REFERENCES skill_source_plugins (source_id, name) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, sha) REFERENCES skill_blobs (tenant_id, sha)
);
CREATE INDEX skill_source_plugin_files_blob ON skill_source_plugin_files (tenant_id, sha);

-- Who accepted a hook or local server. It refers to the source only, so that
-- rewriting the plugin rows keeps it.
CREATE TABLE skill_plugin_programs (
    source_id        UUID NOT NULL REFERENCES skill_sources (id) ON DELETE CASCADE,
    plugin           TEXT NOT NULL,
    component_id     TEXT NOT NULL,
    digest           TEXT NOT NULL,
    accepted_by      TEXT NOT NULL,
    accepted_by_name TEXT NOT NULL DEFAULT '',
    accepted_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended            BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (source_id, plugin, component_id)
);

-- The option values of a plugin. A secret option never has one.
CREATE TABLE skill_plugin_options (
    source_id       UUID NOT NULL REFERENCES skill_sources (id) ON DELETE CASCADE,
    plugin          TEXT NOT NULL,
    option_key      TEXT NOT NULL,
    value           JSONB NOT NULL,
    updated_by      TEXT NOT NULL,
    updated_by_name TEXT NOT NULL DEFAULT '',
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, plugin, option_key)
);

-- The MCP server a remote server of a plugin was connected as.
CREATE TABLE skill_plugin_servers (
    source_id         UUID NOT NULL REFERENCES skill_sources (id) ON DELETE CASCADE,
    plugin            TEXT NOT NULL,
    component_id      TEXT NOT NULL,
    server_name       TEXT NOT NULL,
    digest            TEXT NOT NULL,
    definition        JSONB NOT NULL,
    connected_by      TEXT NOT NULL,
    connected_by_name TEXT NOT NULL DEFAULT '',
    connected_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, plugin, component_id)
);

ALTER TABLE skill_bundles ADD COLUMN plugins JSONB NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE skill_bundles DROP COLUMN IF EXISTS plugins;
DROP TABLE IF EXISTS skill_plugin_servers;
DROP TABLE IF EXISTS skill_plugin_options;
DROP TABLE IF EXISTS skill_plugin_programs;
DROP TABLE IF EXISTS skill_source_plugin_files;
ALTER TABLE skill_source_files DROP COLUMN IF EXISTS is_binary;
ALTER TABLE skill_source_skills DROP COLUMN IF EXISTS folder, DROP COLUMN IF EXISTS omitted;
ALTER TABLE skill_source_plugins
    DROP COLUMN IF EXISTS title, DROP COLUMN IF EXISTS version, DROP COLUMN IF EXISTS format,
    DROP COLUMN IF EXISTS author_name, DROP COLUMN IF EXISTS author_url, DROP COLUMN IF EXISTS license,
    DROP COLUMN IF EXISTS homepage, DROP COLUMN IF EXISTS keywords, DROP COLUMN IF EXISTS manifest_path,
    DROP COLUMN IF EXISTS manifest, DROP COLUMN IF EXISTS readme, DROP COLUMN IF EXISTS components,
    DROP COLUMN IF EXISTS omitted, DROP COLUMN IF EXISTS options, DROP COLUMN IF EXISTS dependencies,
    DROP COLUMN IF EXISTS network, DROP COLUMN IF EXISTS warnings, DROP COLUMN IF EXISTS complete, DROP COLUMN IF EXISTS updated_by,
    DROP COLUMN IF EXISTS updated_by_name, DROP COLUMN IF EXISTS updated_at;
