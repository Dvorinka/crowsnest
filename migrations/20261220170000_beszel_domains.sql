-- +goose Up
-- Beszel/PocketBase provenance is internal and empty for existing rows.
ALTER TABLE domains ADD COLUMN source text NOT NULL DEFAULT '';
ALTER TABLE domains ADD COLUMN source_id text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX domains_source_id_unique ON domains (source, source_id)
WHERE source <> '' AND source_id <> '';

-- Snapshot provenance lets an import update only snapshots owned by the same
-- source and preserves user-managed observations during legacy adoption.
ALTER TABLE domain_snapshots ADD COLUMN source text NOT NULL DEFAULT '';
ALTER TABLE domain_snapshots ADD COLUMN source_id text NOT NULL DEFAULT '';
CREATE INDEX domain_snapshots_source ON domain_snapshots (source, source_id)
WHERE source <> '' AND source_id <> '';

-- +goose Down
DROP INDEX IF EXISTS domain_snapshots_source;
ALTER TABLE domain_snapshots DROP COLUMN source_id;
ALTER TABLE domain_snapshots DROP COLUMN source;
DROP INDEX IF EXISTS domains_source_id_unique;
ALTER TABLE domains DROP COLUMN source_id;
ALTER TABLE domains DROP COLUMN source;
