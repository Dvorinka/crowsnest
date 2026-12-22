-- Entities, entity links, and operational change events (v1.1 foundation).
-- +goose Up
CREATE TABLE entities (
    id            text PRIMARY KEY,
    project_id    text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    kind          text NOT NULL CHECK (kind IN ('service', 'host', 'container', 'domain', 'monitor', 'environment', 'release', 'database', 'queue')),
    key           text NOT NULL,
    name          text NOT NULL,
    attrs         jsonb NOT NULL DEFAULT '{}'::jsonb,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, kind, key)
);

CREATE TABLE entity_links (
    project_id   text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    from_id      text NOT NULL REFERENCES entities (id) ON DELETE CASCADE,
    to_id        text NOT NULL REFERENCES entities (id) ON DELETE CASCADE,
    kind         text NOT NULL CHECK (kind IN ('runs_on', 'calls', 'serves', 'checks', 'belongs_to', 'deployed_as')),
    source       text NOT NULL DEFAULT '',
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (from_id, to_id, kind)
);

CREATE TABLE change_events (
    id          text PRIMARY KEY,
    project_id  text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    entity_id   text REFERENCES entities (id) ON DELETE SET NULL,
    kind        text NOT NULL CHECK (kind IN ('deploy', 'config', 'dns', 'tls', 'flag', 'incident', 'note')),
    title       text NOT NULL,
    version     text NOT NULL DEFAULT '',
    environment text NOT NULL DEFAULT '',
    meta        jsonb NOT NULL DEFAULT '{}'::jsonb,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX entities_project_kind_idx ON entities (project_id, kind, name);
CREATE INDEX entity_links_project_from_idx ON entity_links (project_id, from_id);
CREATE INDEX entity_links_project_to_idx ON entity_links (project_id, to_id);
CREATE INDEX change_events_project_occurred_idx ON change_events (project_id, occurred_at DESC);
CREATE INDEX change_events_project_entity_idx ON change_events (project_id, entity_id, occurred_at DESC);

-- Backfill existing domains and monitors into the entity graph.
INSERT INTO entities (id, project_id, kind, key, name, attrs, first_seen_at, last_seen_at)
SELECT 'ent_dom_' || id, project_id, 'domain', name, name, jsonb_build_object('domainId', id), created_at, updated_at
FROM domains
WHERE archived_at IS NULL
ON CONFLICT (project_id, kind, key) DO NOTHING;

INSERT INTO entities (id, project_id, kind, key, name, attrs, first_seen_at, last_seen_at)
SELECT 'ent_mon_' || id, project_id, 'monitor', id, name, jsonb_build_object('monitorId', id, 'type', type, 'target', target), created_at, updated_at
FROM monitors
ON CONFLICT (project_id, kind, key) DO NOTHING;

INSERT INTO entity_links (project_id, from_id, to_id, kind, source, last_seen_at)
SELECT m.project_id, em.id, ed.id, 'checks', 'backfill', now()
FROM monitors m
JOIN entities em ON em.project_id = m.project_id AND em.kind = 'monitor' AND em.key = m.id
JOIN domains d ON d.id = m.domain_id AND d.project_id = m.project_id
JOIN entities ed ON ed.project_id = m.project_id AND ed.kind = 'domain' AND ed.key = d.name
WHERE m.domain_id IS NOT NULL
ON CONFLICT (from_id, to_id, kind) DO NOTHING;

-- +goose Down
DROP TABLE change_events;
DROP TABLE entity_links;
DROP TABLE entities;
