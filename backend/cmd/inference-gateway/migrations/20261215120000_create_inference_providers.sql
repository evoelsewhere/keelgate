-- +goose Up
-- +goose StatementBegin
-- An InferenceProvider is declared in a file and applied by `keelgate apply` through
-- /internal/declared/inferenceproviders (docs/adr/2026-12-15-docker-runtime.md, Decision 4).
-- Each row is one provider. name is the manifest's metadata.name; the gateway registers the
-- provider as <type>:<name>. The spec names its credentials by Secret and key, never by value.
-- resource_uid and generation come from the manifest; the status columns are written by the
-- gateway after it builds the connector.
CREATE TABLE inference_providers (
  name TEXT PRIMARY KEY,
  provider_type TEXT NOT NULL CHECK (provider_type IN ('bedrock', 'vertexai', 'azure', 'compatible')),
  spec JSONB NOT NULL,
  resource_uid TEXT NOT NULL UNIQUE,
  generation BIGINT NOT NULL,
  repository TEXT NOT NULL DEFAULT '',
  phase TEXT NOT NULL DEFAULT '',
  status_reason TEXT NOT NULL DEFAULT '',
  status_message TEXT NOT NULL DEFAULT '',
  observed_generation BIGINT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE inference_providers;
-- +goose StatementEnd
