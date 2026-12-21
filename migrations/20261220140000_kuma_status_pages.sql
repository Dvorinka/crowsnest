-- +goose Up
ALTER TABLE status_pages ADD COLUMN source text NOT NULL DEFAULT '';
ALTER TABLE status_pages ADD COLUMN source_id text NOT NULL DEFAULT '';
ALTER TABLE status_pages ADD COLUMN published boolean NOT NULL DEFAULT true;
CREATE UNIQUE INDEX status_pages_source_id_unique ON status_pages (source, source_id)
WHERE source <> '' AND source_id <> '';

ALTER TABLE monitor_groups ADD COLUMN status_page_id text REFERENCES status_pages (id) ON DELETE CASCADE;
CREATE INDEX monitor_groups_status_page ON monitor_groups (status_page_id, public, active, weight);
ALTER TABLE monitor_group_links ADD COLUMN custom_url text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE monitor_group_links DROP COLUMN custom_url;
DROP INDEX IF EXISTS monitor_groups_status_page;
ALTER TABLE monitor_groups DROP COLUMN status_page_id;
DROP INDEX IF EXISTS status_pages_source_id_unique;
ALTER TABLE status_pages DROP COLUMN published;
ALTER TABLE status_pages DROP COLUMN source_id;
ALTER TABLE status_pages DROP COLUMN source;
