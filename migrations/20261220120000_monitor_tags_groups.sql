-- +goose Up
CREATE TABLE monitor_tags (
    id          text PRIMARY KEY,
    source      text NOT NULL DEFAULT '',
    source_id   text NOT NULL DEFAULT '',
    name        text NOT NULL,
    color       text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX monitor_tags_source_id_unique ON monitor_tags (source, source_id)
WHERE source <> '' AND source_id <> '';

CREATE TABLE monitor_groups (
    id          text PRIMARY KEY,
    source      text NOT NULL DEFAULT '',
    source_id   text NOT NULL DEFAULT '',
    name        text NOT NULL,
    public      boolean NOT NULL DEFAULT false,
    active      boolean NOT NULL DEFAULT true,
    weight      integer NOT NULL DEFAULT 1000,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX monitor_groups_source_id_unique ON monitor_groups (source, source_id)
WHERE source <> '' AND source_id <> '';

CREATE TABLE monitor_tag_links (
    id          bigserial PRIMARY KEY,
    monitor_id  text NOT NULL REFERENCES monitors (id) ON DELETE CASCADE,
    tag_id      text NOT NULL REFERENCES monitor_tags (id) ON DELETE CASCADE,
    value       text NOT NULL DEFAULT '',
    source      text NOT NULL DEFAULT '',
    source_id   text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (monitor_id, tag_id, value)
);
CREATE UNIQUE INDEX monitor_tag_links_source_id_unique ON monitor_tag_links (source, source_id)
WHERE source <> '' AND source_id <> '';

CREATE TABLE monitor_group_links (
    id          bigserial PRIMARY KEY,
    monitor_id  text NOT NULL REFERENCES monitors (id) ON DELETE CASCADE,
    group_id    text NOT NULL REFERENCES monitor_groups (id) ON DELETE CASCADE,
    weight      integer NOT NULL DEFAULT 1000,
    send_url    boolean NOT NULL DEFAULT false,
    source      text NOT NULL DEFAULT '',
    source_id   text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (monitor_id, group_id)
);
CREATE UNIQUE INDEX monitor_group_links_source_id_unique ON monitor_group_links (source, source_id)
WHERE source <> '' AND source_id <> '';

-- +goose Down
DROP TABLE monitor_group_links;
DROP TABLE monitor_tag_links;
DROP TABLE monitor_groups;
DROP TABLE monitor_tags;
