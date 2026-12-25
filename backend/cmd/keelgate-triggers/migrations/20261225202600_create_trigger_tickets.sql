-- +goose Up
-- +goose StatementBegin
-- An issue or a pull request as the last delivery about it described it. keelgate-agents reads it for the page of tickets.
CREATE TABLE trigger_tickets (
    tenant_id TEXT NOT NULL,
    -- The key of the outside object, as run_objects.object_key.
    object_key TEXT NOT NULL,
    -- The source whose delivery wrote the row last.
    source_id TEXT NOT NULL,
    title TEXT NOT NULL,
    url TEXT NOT NULL,
    -- All labels, each as {"name", "since"}. since is missing when the event that set the label was not seen. NULL says
    -- that the labels are not known, as after the source was turned off.
    labels JSONB,
    -- The provider's time of the ticket's last change, by which a late delivery is told.
    changed_at TIMESTAMPTZ NOT NULL,
    heard_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, object_key)
);

CREATE INDEX idx_trigger_tickets_source ON trigger_tickets (source_id);
CREATE INDEX idx_trigger_tickets_heard ON trigger_tickets (heard_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE trigger_tickets;
-- +goose StatementEnd
