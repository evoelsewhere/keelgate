-- +goose Up
-- +goose StatementBegin
-- When a night last tried an owner and did not get through its notes, and how many such nights in a row had an answer.
-- looked_at stays where it was then, so the notes come back.
ALTER TABLE memory_dream_owners ADD COLUMN tried_at TIMESTAMPTZ, ADD COLUMN tries INTEGER NOT NULL DEFAULT 0;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE memory_dream_owners DROP COLUMN tries, DROP COLUMN tried_at;
-- +goose StatementEnd
