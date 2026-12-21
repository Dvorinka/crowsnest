-- +goose Up
-- Imported check results retain their Kuma provenance without changing the
-- public check-result response. Empty provenance remains valid for legacy and
-- user-managed samples.
ALTER TABLE check_results ADD COLUMN source text NOT NULL DEFAULT '';
ALTER TABLE check_results ADD COLUMN source_id text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX check_results_source_id_unique ON check_results (source, source_id)
WHERE source <> '' AND source_id <> '';

-- This is a deduplication ledger, not a second history store. It survives raw
-- sample retention so re-importing an already counted sample cannot add its
-- daily rollup twice.
CREATE TABLE check_result_imports (
    source          text NOT NULL,
    source_id       text NOT NULL,
    monitor_id      text NOT NULL,
    check_result_id bigint REFERENCES check_results (id) ON DELETE SET NULL,
    imported_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source, source_id)
);

-- +goose Down
DROP TABLE check_result_imports;
DROP INDEX IF EXISTS check_results_source_id_unique;
ALTER TABLE check_results DROP COLUMN source_id;
ALTER TABLE check_results DROP COLUMN source;
