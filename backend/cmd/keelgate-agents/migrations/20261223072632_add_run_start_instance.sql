-- +goose Up
-- +goose StatementBegin
-- The instance that may hold a session of a run waiting to start again: its creation failed and it could not be
-- closed. The run is not started on another instance while that one is there.
ALTER TABLE runs ADD COLUMN start_instance TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN start_instance;
-- +goose StatementEnd
