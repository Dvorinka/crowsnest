-- +goose Up
-- Import provenance is empty for existing and non-imported monitors. The
-- partial unique index allows any number of legacy rows while preventing
-- duplicate source IDs for imported monitors.
ALTER TABLE monitors ADD COLUMN source text NOT NULL DEFAULT '';
ALTER TABLE monitors ADD COLUMN source_id text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX monitors_source_id_unique ON monitors (source, source_id)
WHERE source <> '' AND source_id <> '';

-- +goose Down
DROP INDEX IF EXISTS monitors_source_id_unique;
ALTER TABLE monitors DROP COLUMN source_id;
ALTER TABLE monitors DROP COLUMN source;
