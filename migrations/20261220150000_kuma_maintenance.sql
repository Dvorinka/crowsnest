-- +goose Up
ALTER TABLE maintenance_windows ADD COLUMN source text NOT NULL DEFAULT '';
ALTER TABLE maintenance_windows ADD COLUMN source_id text NOT NULL DEFAULT '';
ALTER TABLE maintenance_windows ADD COLUMN active boolean NOT NULL DEFAULT true;
CREATE UNIQUE INDEX maintenance_windows_source_id_unique ON maintenance_windows (source, source_id)
WHERE source <> '' AND source_id <> '';

CREATE TABLE maintenance_window_monitor_links (
    id          bigserial PRIMARY KEY,
    window_id   text NOT NULL REFERENCES maintenance_windows (id) ON DELETE CASCADE,
    monitor_id  text NOT NULL REFERENCES monitors (id) ON DELETE CASCADE,
    source      text NOT NULL DEFAULT '',
    source_id   text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (window_id, monitor_id)
);
CREATE UNIQUE INDEX maintenance_window_monitor_links_source_id_unique ON maintenance_window_monitor_links (source, source_id)
WHERE source <> '' AND source_id <> '';
CREATE INDEX maintenance_window_monitor_links_window ON maintenance_window_monitor_links (window_id, monitor_id);
CREATE INDEX maintenance_window_monitor_links_monitor ON maintenance_window_monitor_links (monitor_id, window_id);

CREATE TABLE maintenance_window_status_page_links (
    id           bigserial PRIMARY KEY,
    window_id    text NOT NULL REFERENCES maintenance_windows (id) ON DELETE CASCADE,
    status_page_id text NOT NULL REFERENCES status_pages (id) ON DELETE CASCADE,
    source       text NOT NULL DEFAULT '',
    source_id    text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (window_id, status_page_id)
);
CREATE UNIQUE INDEX maintenance_window_status_page_links_source_id_unique ON maintenance_window_status_page_links (source, source_id)
WHERE source <> '' AND source_id <> '';
CREATE INDEX maintenance_window_status_page_links_window ON maintenance_window_status_page_links (window_id, status_page_id);
CREATE INDEX maintenance_window_status_page_links_page ON maintenance_window_status_page_links (status_page_id, window_id);

-- +goose Down
DROP TABLE maintenance_window_status_page_links;
DROP TABLE maintenance_window_monitor_links;
DROP INDEX IF EXISTS maintenance_windows_source_id_unique;
ALTER TABLE maintenance_windows DROP COLUMN active;
ALTER TABLE maintenance_windows DROP COLUMN source_id;
ALTER TABLE maintenance_windows DROP COLUMN source;
