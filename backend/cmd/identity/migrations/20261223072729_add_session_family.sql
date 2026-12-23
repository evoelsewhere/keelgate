-- +goose Up
-- +goose StatementBegin
ALTER TABLE identity_sessions ADD COLUMN family_id TEXT;

CREATE INDEX idx_identity_sessions_family_id ON identity_sessions (family_id) WHERE family_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_identity_sessions_family_id;

ALTER TABLE identity_sessions DROP COLUMN IF EXISTS family_id;
-- +goose StatementEnd
