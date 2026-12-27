-- +goose Up
-- +goose StatementBegin
-- What the agents of a factory may use and cost. A factory without a row has no limit. The id is that of the factory or of
-- the import that holds it, so the limit stays when the repository is disconnected.
CREATE TABLE factory_limits (
    tenant_id TEXT NOT NULL,
    factory_id TEXT NOT NULL,
    allowed JSONB NOT NULL,
    updated_by TEXT NOT NULL,
    updated_at TIMESTAMPTZ DEFAULT now() NOT NULL,
    CONSTRAINT factory_limits_pkey PRIMARY KEY (tenant_id, factory_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS factory_limits;
-- +goose StatementEnd
