-- +goose Up
-- +goose StatementBegin
-- What a queued run waits for, as its last attempt to start found it, and since when. NULL before the first attempt and
-- once the run is placed. It is written with the release of the claim, so it costs no write of its own.
ALTER TABLE runs ADD COLUMN wait_for JSONB, ADD COLUMN waiting_since TIMESTAMPTZ;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE runs DROP COLUMN waiting_since, DROP COLUMN wait_for;
-- +goose StatementEnd
