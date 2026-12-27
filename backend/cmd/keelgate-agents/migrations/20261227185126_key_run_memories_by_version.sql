-- +goose Up
-- +goose StatementBegin
-- A run that finds a newer version of a note than it started with has read both. What it says counts for the latest.
ALTER TABLE run_memories DROP CONSTRAINT run_memories_pkey, ADD CONSTRAINT run_memories_pkey PRIMARY KEY (run_id, memory_id, version);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- It fails, and changes nothing, once a run has read two versions of a note: the old key has no place for the second.
ALTER TABLE run_memories DROP CONSTRAINT run_memories_pkey, ADD CONSTRAINT run_memories_pkey PRIMARY KEY (run_id, memory_id);
-- +goose StatementEnd
