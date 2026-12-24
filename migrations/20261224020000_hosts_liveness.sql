-- +goose Up
ALTER TABLE hosts
    ADD COLUMN interval_seconds integer NOT NULL DEFAULT 10 CHECK (interval_seconds > 0);

-- +goose Down
ALTER TABLE hosts
    DROP COLUMN interval_seconds;
