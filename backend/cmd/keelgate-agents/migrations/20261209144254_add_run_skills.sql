-- +goose Up
-- The bundles and skills a run started with, with each skill's commit and
-- without file content.
-- NULL for a run whose session was created without them.
ALTER TABLE runs ADD COLUMN skills JSONB;

-- +goose Down
ALTER TABLE runs DROP COLUMN IF EXISTS skills;
