-- +goose Up
-- +goose StatementBegin
-- The files a saved theme names. unused_since is NULL while the saved theme names the file.
CREATE TABLE theme_assets (
    name TEXT NOT NULL,
    content BYTEA NOT NULL,
    content_type TEXT NOT NULL,
    uploaded_by TEXT DEFAULT '' NOT NULL,
    uploaded_at TIMESTAMPTZ DEFAULT NOW() NOT NULL,
    unused_since TIMESTAMPTZ DEFAULT NOW(),
    CONSTRAINT theme_assets_pkey PRIMARY KEY (name)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS theme_assets;
-- +goose StatementEnd
