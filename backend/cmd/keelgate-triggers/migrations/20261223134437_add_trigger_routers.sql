-- +goose Up
-- The kind of router and whether it may start several agents.
-- See docs/adr/2026-12-23-trigger-routers-and-decision-providers.md.
-- +goose StatementBegin
ALTER TABLE trigger_routes ADD COLUMN router_kind TEXT DEFAULT 'decision' NOT NULL;
ALTER TABLE trigger_routes ADD COLUMN multiple_agents BOOLEAN DEFAULT false NOT NULL;
ALTER TABLE trigger_routes ADD CONSTRAINT trigger_routes_router_kind_check CHECK (router_kind IN ('decision', 'chat'));
-- +goose StatementEnd

-- The choice is recorded before a run starts, with the answer for each candidate.
-- +goose StatementBegin
ALTER TABLE trigger_routing_decisions ADD COLUMN router_kind TEXT DEFAULT 'decision' NOT NULL;
ALTER TABLE trigger_routing_decisions ADD COLUMN preset TEXT;
ALTER TABLE trigger_routing_decisions ADD COLUMN candidates JSONB DEFAULT '[]'::jsonb NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE trigger_routing_decisions DROP COLUMN candidates;
ALTER TABLE trigger_routing_decisions DROP COLUMN preset;
ALTER TABLE trigger_routing_decisions DROP COLUMN router_kind;
ALTER TABLE trigger_routes DROP CONSTRAINT trigger_routes_router_kind_check;
ALTER TABLE trigger_routes DROP COLUMN multiple_agents;
ALTER TABLE trigger_routes DROP COLUMN router_kind;
-- +goose StatementEnd
