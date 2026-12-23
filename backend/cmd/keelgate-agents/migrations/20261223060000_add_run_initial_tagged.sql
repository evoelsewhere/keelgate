-- +goose Up
-- +goose StatementBegin
-- What the agent is told about the things a run's first message tags. It is written when the run is created, where
-- the starter's access is known, and read when the message is delivered
-- (docs/adr/2026-12-23-chat-composer.md, Decision 2).
ALTER TABLE runs ADD COLUMN initial_tagged TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN initial_tagged;
-- +goose StatementEnd
