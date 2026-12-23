-- +goose Up
-- +goose StatementBegin
-- When a source last accepted a request, so that the console can tell an integration that has received its first
-- event from one that waits for it (docs/adr/2026-12-23-console-slack-gitlab-plane-atlassian.md, section 4).
ALTER TABLE webhook_sources ADD COLUMN last_accepted_at TIMESTAMPTZ;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE webhook_sources DROP COLUMN last_accepted_at;
-- +goose StatementEnd
