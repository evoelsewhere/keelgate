-- +goose Up
-- +goose StatementBegin
-- What keelgate.yml says about the import for people: a sentence, and how the work goes through it. NULL is a file
-- without a flow.
ALTER TABLE repository_imports ADD COLUMN description TEXT NOT NULL DEFAULT '', ADD COLUMN flow JSONB;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE repository_imports DROP COLUMN flow, DROP COLUMN description;
-- +goose StatementEnd
