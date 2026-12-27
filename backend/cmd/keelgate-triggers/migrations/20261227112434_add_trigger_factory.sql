-- +goose Up
-- +goose StatementBegin
-- The factory of a trigger that starts no agent, such as one that sends a message. Any other trigger belongs to the
-- factories of the agents it starts. NULL is the import that resource_uid names, and else General.
ALTER TABLE triggers ADD COLUMN factory_id TEXT;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE triggers DROP COLUMN factory_id;
-- +goose StatementEnd
