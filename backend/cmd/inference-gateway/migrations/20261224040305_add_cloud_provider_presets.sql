-- +goose Up
-- +goose StatementBegin
-- The console also makes providers of AWS Bedrock, Google Vertex AI and Azure
-- (docs/adr/2026-12-24-console-cloud-providers.md). sealed_api_key holds their
-- credential too: a key pair or a service account key as JSON, or an API key.
ALTER TABLE inference_providers
  DROP CONSTRAINT inference_providers_preset_check,
  ADD CONSTRAINT inference_providers_preset_check
    CHECK (preset IN ('', 'anthropic', 'openai', 'compatible', 'bedrock', 'vertexai', 'azure'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- This fails, and changes nothing, while a cloud provider of the console
-- exists. Delete those providers first.
ALTER TABLE inference_providers
  DROP CONSTRAINT inference_providers_preset_check,
  ADD CONSTRAINT inference_providers_preset_check
    CHECK (preset IN ('', 'anthropic', 'openai', 'compatible'));
-- +goose StatementEnd
