-- +goose Up
-- +goose StatementBegin
-- Sandbox images and Graders can be added in the console
-- (docs/adr/2026-12-23-console-sandbox-images-and-graders.md). origin '' is a row of a file.
ALTER TABLE sandbox_images
    ADD COLUMN origin             TEXT        NOT NULL DEFAULT '' CHECK (origin IN ('', 'console')),
    ADD COLUMN version            BIGINT      NOT NULL DEFAULT 1,
    ADD COLUMN created_by         TEXT        NOT NULL DEFAULT '',
    ADD COLUMN updated_by         TEXT        NOT NULL DEFAULT '',
    -- The registry user and password, sealed for the tenant, the name and registry_host.
    ADD COLUMN sealed_credentials TEXT        NOT NULL DEFAULT '',
    ADD COLUMN registry_host      TEXT        NOT NULL DEFAULT '',
    ADD COLUMN download_error     TEXT        NOT NULL DEFAULT '',
    ADD COLUMN download_failed_at TIMESTAMPTZ;

ALTER TABLE graders
    ADD COLUMN origin     TEXT   NOT NULL DEFAULT '' CHECK (origin IN ('', 'console')),
    ADD COLUMN version    BIGINT NOT NULL DEFAULT 1,
    ADD COLUMN created_by TEXT   NOT NULL DEFAULT '',
    ADD COLUMN updated_by TEXT   NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE graders
    DROP COLUMN origin,
    DROP COLUMN version,
    DROP COLUMN created_by,
    DROP COLUMN updated_by;

ALTER TABLE sandbox_images
    DROP COLUMN origin,
    DROP COLUMN version,
    DROP COLUMN created_by,
    DROP COLUMN updated_by,
    DROP COLUMN sealed_credentials,
    DROP COLUMN registry_host,
    DROP COLUMN download_error,
    DROP COLUMN download_failed_at;
-- +goose StatementEnd
