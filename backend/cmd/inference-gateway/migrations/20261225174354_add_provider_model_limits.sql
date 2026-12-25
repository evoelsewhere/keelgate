-- +goose Up
-- +goose StatementBegin
-- The limits of a provider model that an admin set. NULL leaves what the
-- provider or the model catalog says.
ALTER TABLE provider_model_overrides
    ADD COLUMN IF NOT EXISTS context_window    BIGINT,
    ADD COLUMN IF NOT EXISTS max_output_tokens BIGINT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE provider_model_overrides
    DROP COLUMN IF EXISTS context_window,
    DROP COLUMN IF EXISTS max_output_tokens;
-- +goose StatementEnd
