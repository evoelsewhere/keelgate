-- +goose Up
-- +goose StatementBegin
-- The sandbox images each tenant declares and the verdict on each: its pinned digest and its Valid condition. The images
-- the platform provides are not rows; keelgate-agents reads them from its config.
CREATE TABLE sandbox_images (
    tenant_id    TEXT        NOT NULL,
    name         TEXT        NOT NULL,
    namespace    TEXT        NOT NULL,
    resource_uid TEXT        NOT NULL,
    repository   TEXT        NOT NULL DEFAULT '',
    generation   BIGINT      NOT NULL DEFAULT 0,
    spec         JSONB       NOT NULL,
    status       JSONB       NOT NULL,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, name)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE sandbox_images;
-- +goose StatementEnd
