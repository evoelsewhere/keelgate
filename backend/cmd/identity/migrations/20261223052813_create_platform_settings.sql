-- +goose Up
-- +goose StatementBegin
CREATE TABLE platform_settings (
    key TEXT NOT NULL,
    value JSONB,
    version BIGINT DEFAULT 0 NOT NULL,
    updated_by TEXT DEFAULT '' NOT NULL,
    updated_at TIMESTAMPTZ,
    CONSTRAINT platform_settings_pkey PRIMARY KEY (key)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS platform_settings;
-- +goose StatementEnd
