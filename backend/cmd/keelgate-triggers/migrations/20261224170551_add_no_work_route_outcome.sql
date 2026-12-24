-- +goose Up
-- no_work records a router that is sure the message asks for no work: no run starts, and no fallback applies.
-- +goose StatementBegin
ALTER TABLE trigger_routing_decisions DROP CONSTRAINT trigger_routing_decisions_outcome_check;
ALTER TABLE trigger_routing_decisions ADD CONSTRAINT trigger_routing_decisions_outcome_check
    CHECK (outcome IN ('new_run', 'joined_run', 'fallback_run', 'no_run', 'no_work'));
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE trigger_routing_decisions DROP CONSTRAINT trigger_routing_decisions_outcome_check;
ALTER TABLE trigger_routing_decisions ADD CONSTRAINT trigger_routing_decisions_outcome_check
    CHECK (outcome IN ('new_run', 'joined_run', 'fallback_run', 'no_run')) NOT VALID;
-- +goose StatementEnd
