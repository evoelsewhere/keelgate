-- +goose Up
-- +goose StatementBegin
-- held takes the place of items: what the pull request holds by "agents/po", with the id and the state of each, so that the
-- import takes over the same rows and only while they are unchanged. closed_at is when the pull request was closed without a
-- merge: it is looked at for some weeks more, since it can be opened again.
ALTER TABLE factory_exports
    DROP COLUMN items,
    ADD COLUMN held JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN closed_at TIMESTAMPTZ;
DROP INDEX factory_exports_due_idx;
CREATE INDEX factory_exports_due_idx ON factory_exports (next_check_at);

-- Until when somebody opens the pull request of the factory, NULL for nobody.
ALTER TABLE factories ADD COLUMN exporting_until TIMESTAMPTZ;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE factories DROP COLUMN exporting_until;
DROP INDEX factory_exports_due_idx;
CREATE INDEX factory_exports_due_idx ON factory_exports (next_check_at) WHERE state = 'open';
ALTER TABLE factory_exports
    DROP COLUMN closed_at,
    DROP COLUMN held,
    ADD COLUMN items TEXT[] NOT NULL DEFAULT '{}';
-- +goose StatementEnd
