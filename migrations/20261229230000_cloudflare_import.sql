-- Cloudflare read-only token connection, imported zone registry and sync state.
-- The token is stored encrypted (AES-256-GCM with CROWSNEST_SECRET_KEY); only
-- a short hint is returned by the API.

-- +goose Up
CREATE TABLE cloudflare_credentials (
    project_id         text PRIMARY KEY REFERENCES project (id) ON DELETE CASCADE,
    token_cipher       bytea NOT NULL,
    token_hint         text NOT NULL DEFAULT '',
    api_base           text NOT NULL DEFAULT '',
    last_zone_sync_at  timestamptz,
    last_error         text NOT NULL DEFAULT '',
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE cloudflare_zones (
    project_id     text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    zone_id        text NOT NULL,
    zone_name      text NOT NULL,
    status         text NOT NULL DEFAULT '',
    name_servers   text[] NOT NULL DEFAULT '{}',
    domain_id      text REFERENCES domains (id) ON DELETE SET NULL,
    tracked        boolean NOT NULL DEFAULT true,
    last_synced_at timestamptz,
    last_error     text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, zone_id)
);

CREATE INDEX cloudflare_zones_project_name_idx ON cloudflare_zones (project_id, zone_name);
CREATE INDEX cloudflare_zones_domain_idx ON cloudflare_zones (domain_id);

-- +goose Down
DROP TABLE IF EXISTS cloudflare_zones;
DROP TABLE IF EXISTS cloudflare_credentials;
