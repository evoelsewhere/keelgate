-- +goose Up
-- +goose StatementBegin
-- The regular check of each GitHub integration by using its connection. uid is the integration's UID, so a new one of
-- the same name starts with nothing found.
CREATE TABLE integration_checks (
    tenant_id TEXT NOT NULL,
    uid TEXT NOT NULL,
    -- When the next check is due. A process that makes one moves it first, so that no other does.
    due_at TIMESTAMPTZ NOT NULL,
    -- When GitHub last answered a check, and whether it answered the last one. Both are NULL before the first.
    answered_at TIMESTAMPTZ,
    answered BOOLEAN,
    -- How many checks in a row met a rate limit of GitHub.
    rate_limits INTEGER NOT NULL DEFAULT 0,
    -- The parts at fault, each with how many checks in a row found it. It holds no credential.
    findings JSONB NOT NULL DEFAULT '{}',
    PRIMARY KEY (tenant_id, uid)
);

CREATE INDEX idx_integration_checks_due ON integration_checks (due_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE integration_checks;
-- +goose StatementEnd
