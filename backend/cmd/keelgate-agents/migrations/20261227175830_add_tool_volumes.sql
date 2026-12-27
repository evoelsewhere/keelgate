-- +goose Up
-- +goose StatementBegin
-- The software volumes of the host that no container mounts, and since when, so that the time without use outlasts a
-- restart. A volume in use has no row.
CREATE TABLE unused_tool_volumes (
    volume       TEXT        PRIMARY KEY,
    unused_since TIMESTAMPTZ NOT NULL
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE unused_tool_volumes;
-- +goose StatementEnd
