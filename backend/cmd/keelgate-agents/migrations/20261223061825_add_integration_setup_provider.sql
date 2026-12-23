-- +goose Up
-- +goose StatementBegin
-- The provider of an unfinished setup (docs/adr/2026-12-23-console-slack-gitlab-plane-atlassian.md, section 1).
-- The setups that exist are GitHub's.
ALTER TABLE integration_setups ADD COLUMN provider TEXT NOT NULL DEFAULT 'github';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE integration_setups DROP COLUMN provider;
-- +goose StatementEnd
