-- +goose Up
-- +goose StatementBegin
-- A provider is declared in a file or made in the console (docs/adr/2026-12-23-console-setup.md, section 2).
-- A console row has source api, a preset, and its API key sealed by the key of the install. Its
-- resource_uid is console:<uuid> and its generation is the version the API compares on a write.
ALTER TABLE inference_providers
  ADD COLUMN source TEXT NOT NULL DEFAULT 'declared' CHECK (source IN ('declared', 'api')),
  ADD COLUMN preset TEXT NOT NULL DEFAULT '' CHECK (preset IN ('', 'anthropic', 'openai', 'compatible')),
  ADD COLUMN enabled BOOLEAN NOT NULL DEFAULT true,
  ADD COLUMN sealed_api_key TEXT NOT NULL DEFAULT '',
  ADD COLUMN credential_updated_at TIMESTAMPTZ,
  ADD COLUMN created_by TEXT NOT NULL DEFAULT '',
  ADD COLUMN updated_by TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE inference_providers
  DROP COLUMN updated_by,
  DROP COLUMN created_by,
  DROP COLUMN credential_updated_at,
  DROP COLUMN sealed_api_key,
  DROP COLUMN enabled,
  DROP COLUMN preset,
  DROP COLUMN source;
-- +goose StatementEnd
