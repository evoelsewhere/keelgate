-- +goose Up
-- +goose StatementBegin
-- Whether the sender restriction of the trigger let the sender in, which makes the cause of the run known.
ALTER TABLE runs ADD COLUMN sender_listed BOOLEAN NOT NULL DEFAULT false;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN sender_listed;
-- +goose StatementEnd
