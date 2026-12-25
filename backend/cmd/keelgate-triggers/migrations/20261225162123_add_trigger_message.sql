-- +goose Up
-- +goose StatementBegin
-- A trigger whose target is a message. message holds where it goes, without the address, which is sealed in
-- message_secret. trigger_messages holds what each trigger said last, so that it says the same thing once an hour.
ALTER TABLE triggers ADD COLUMN message JSONB;
ALTER TABLE triggers ADD COLUMN message_secret TEXT;
ALTER TABLE triggers DROP CONSTRAINT triggers_target_kind_check;
ALTER TABLE triggers ADD CONSTRAINT triggers_target_kind_check CHECK (
    (target_kind = 'agent' AND agent_type_id IS NOT NULL)
    OR (target_kind = 'routed' AND agent_type_id IS NULL)
    OR (target_kind = 'message' AND agent_type_id IS NULL AND message IS NOT NULL)
);
ALTER TABLE trigger_delivery_runs DROP CONSTRAINT trigger_delivery_runs_status_check;
ALTER TABLE trigger_delivery_runs ADD CONSTRAINT trigger_delivery_runs_status_check
    CHECK (status IN ('dispatched', 'joined', 'unrouted', 'failed', 'filtered', 'denied', 'superseded', 'dropped', 'paused', 'cancelled', 'sent', 'repeated'));
CREATE TABLE trigger_messages (
    trigger_id  TEXT        NOT NULL REFERENCES triggers(id) ON DELETE CASCADE,
    key         TEXT        NOT NULL,
    tenant_id   TEXT        NOT NULL,
    delivery_id TEXT        NOT NULL,
    said_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (trigger_id, key)
);
CREATE INDEX trigger_messages_said_idx ON trigger_messages (said_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE trigger_messages;
ALTER TABLE trigger_delivery_runs DROP CONSTRAINT trigger_delivery_runs_status_check;
ALTER TABLE trigger_delivery_runs ADD CONSTRAINT trigger_delivery_runs_status_check
    CHECK (status IN ('dispatched', 'joined', 'unrouted', 'failed', 'filtered', 'denied', 'superseded', 'dropped', 'paused', 'cancelled')) NOT VALID;
ALTER TABLE triggers DROP CONSTRAINT triggers_target_kind_check;
ALTER TABLE triggers ADD CONSTRAINT triggers_target_kind_check CHECK (
    (target_kind = 'agent' AND agent_type_id IS NOT NULL)
    OR (target_kind = 'routed' AND agent_type_id IS NULL)
) NOT VALID;
ALTER TABLE triggers DROP COLUMN message_secret;
ALTER TABLE triggers DROP COLUMN message;
-- +goose StatementEnd
