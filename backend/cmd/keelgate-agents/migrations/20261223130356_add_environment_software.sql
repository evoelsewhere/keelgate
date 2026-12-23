-- +goose Up
-- +goose StatementBegin
-- The software, the plain variables and the setup script of an environment
-- (docs/adr/2026-12-23-environment-software-and-sizes.md, D6).
ALTER TABLE environments ADD COLUMN software JSONB NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE environments ADD COLUMN variables JSONB NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE environments ADD COLUMN setup_script TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE environments DROP COLUMN software;
ALTER TABLE environments DROP COLUMN variables;
ALTER TABLE environments DROP COLUMN setup_script;
-- +goose StatementEnd
