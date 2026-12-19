-- crowsnest base schema: identity, domain tracking, uptime checks, incidents,
-- notifications and the Postgres job queue.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE users (
    id            text PRIMARY KEY,
    email         citext NOT NULL UNIQUE,
    name          text NOT NULL,
    password_hash text NOT NULL,
    role          text NOT NULL CHECK (role IN ('owner', 'admin', 'viewer')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    id           text PRIMARY KEY,
    user_id      text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash   bytea NOT NULL UNIQUE,
    csrf_token   text NOT NULL,
    expires_at   timestamptz NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sessions_user ON sessions (user_id);
CREATE INDEX sessions_expiry ON sessions (expires_at);

CREATE TABLE api_keys (
    id           text PRIMARY KEY,
    user_id      text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         text NOT NULL,
    prefix       text NOT NULL,
    token_hash   bytea NOT NULL UNIQUE,
    scopes       text[] NOT NULL CHECK (cardinality(scopes) > 0),
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz
);

CREATE INDEX api_keys_user ON api_keys (user_id);

CREATE TABLE settings (
    id                       smallint PRIMARY KEY CHECK (id = 1),
    org_name                 text NOT NULL DEFAULT 'crowsnest',
    public_url               text NOT NULL DEFAULT '',
    domain_recheck_seconds   integer NOT NULL DEFAULT 21600,
    retention_days           integer NOT NULL DEFAULT 90,
    quiet_hours              jsonb NOT NULL DEFAULT '{}',
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now()
);

INSERT INTO settings (id) VALUES (1);

CREATE TABLE domains (
    id                    text PRIMARY KEY,
    name                  text NOT NULL UNIQUE,
    unicode_name          text NOT NULL,
    registrable           text NOT NULL,
    tags                  text[] NOT NULL DEFAULT '{}',
    verification_token    text NOT NULL,
    verification_method   text,
    verified_at           timestamptz,
    archived_at           timestamptz,
    domain_thresholds     integer[] NOT NULL DEFAULT '{30,14,7,1}',
    cert_thresholds       integer[] NOT NULL DEFAULT '{14,7,3,1}',
    next_registration_at  timestamptz NOT NULL DEFAULT now(),
    next_dns_at           timestamptz NOT NULL DEFAULT now(),
    next_tls_at           timestamptz NOT NULL DEFAULT now(),
    next_hosting_at       timestamptz NOT NULL DEFAULT now(),
    next_headers_at       timestamptz NOT NULL DEFAULT now(),
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX domains_active ON domains (name) WHERE archived_at IS NULL;
CREATE INDEX domains_tags ON domains USING gin (tags);

CREATE TABLE domain_snapshots (
    id          bigserial PRIMARY KEY,
    domain_id   text NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    section     text NOT NULL CHECK (section IN ('registration', 'dns', 'tls', 'hosting', 'headers', 'seo')),
    state       text NOT NULL CHECK (state IN ('pending', 'confirmed', 'error')),
    data        jsonb NOT NULL DEFAULT '{}',
    hash        text NOT NULL,
    error       text,
    fetched_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX domain_snapshots_latest ON domain_snapshots (domain_id, section, fetched_at DESC);
CREATE INDEX domain_snapshots_state ON domain_snapshots (domain_id, section, state, fetched_at DESC);

CREATE TABLE domain_changes (
    id            bigserial PRIMARY KEY,
    domain_id     text NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    section       text NOT NULL,
    path          text NOT NULL,
    prior_value   jsonb,
    next_value    jsonb,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    confirmed_at  timestamptz NOT NULL DEFAULT now(),
    notified_at   timestamptz
);

CREATE INDEX domain_changes_domain ON domain_changes (domain_id, confirmed_at DESC);
CREATE INDEX domain_changes_unnotified ON domain_changes (confirmed_at) WHERE notified_at IS NULL;

CREATE TABLE monitors (
    id               text PRIMARY KEY,
    name             text NOT NULL,
    type             text NOT NULL CHECK (type IN ('http', 'keyword', 'json', 'tcp', 'ping', 'dns', 'tls', 'push')),
    target           text NOT NULL,
    domain_id        text REFERENCES domains (id) ON DELETE SET NULL,
    status           text NOT NULL DEFAULT 'up' CHECK (status IN ('up', 'degraded', 'down', 'paused')),
    interval_seconds integer NOT NULL CHECK (interval_seconds >= 5),
    timeout_seconds  integer NOT NULL DEFAULT 10 CHECK (timeout_seconds BETWEEN 1 AND 120),
    retries          integer NOT NULL DEFAULT 2 CHECK (retries BETWEEN 0 AND 10),
    config           jsonb NOT NULL DEFAULT '{}',
    next_run_at      timestamptz NOT NULL DEFAULT now(),
    last_check_at    timestamptz,
    paused_at        timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX monitors_due ON monitors (next_run_at) WHERE paused_at IS NULL;
CREATE INDEX monitors_domain ON monitors (domain_id);

CREATE TABLE check_results (
    id          bigserial PRIMARY KEY,
    monitor_id  text NOT NULL REFERENCES monitors (id) ON DELETE CASCADE,
    status      text NOT NULL CHECK (status IN ('up', 'degraded', 'down')),
    latency_ms  integer,
    error       text,
    details     jsonb NOT NULL DEFAULT '{}',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX check_results_monitor ON check_results (monitor_id, created_at DESC);
CREATE INDEX check_results_retention ON check_results (created_at);

CREATE TABLE check_rollups (
    monitor_id  text NOT NULL REFERENCES monitors (id) ON DELETE CASCADE,
    day         date NOT NULL,
    total       integer NOT NULL DEFAULT 0,
    up          integer NOT NULL DEFAULT 0,
    degraded    integer NOT NULL DEFAULT 0,
    down        integer NOT NULL DEFAULT 0,
    avg_ms      integer,
    min_ms      integer,
    max_ms      integer,
    latency_sum bigint NOT NULL DEFAULT 0,
    latency_n   integer NOT NULL DEFAULT 0,
    PRIMARY KEY (monitor_id, day)
);

CREATE TABLE incidents (
    id          text PRIMARY KEY,
    monitor_id  text NOT NULL REFERENCES monitors (id) ON DELETE CASCADE,
    title       text NOT NULL,
    state       text NOT NULL CHECK (state IN ('open', 'resolved')),
    started_at  timestamptz NOT NULL DEFAULT now(),
    resolved_at timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX incidents_monitor ON incidents (monitor_id, started_at DESC);
CREATE INDEX incidents_open ON incidents (state) WHERE state = 'open';

CREATE TABLE incident_events (
    id          bigserial PRIMARY KEY,
    incident_id text NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
    text        text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX incident_events_incident ON incident_events (incident_id, created_at);

CREATE TABLE notification_channels (
    id         text PRIMARY KEY,
    name       text NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('email', 'webhook')),
    target     text NOT NULL,
    events     text[] NOT NULL DEFAULT '{down,expiry,change}',
    enabled    boolean NOT NULL DEFAULT true,
    config     jsonb NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE notifications (
    id              bigserial PRIMARY KEY,
    channel_id      text REFERENCES notification_channels (id) ON DELETE CASCADE,
    subject         text NOT NULL,
    body            text NOT NULL,
    payload         jsonb NOT NULL DEFAULT '{}',
    status          text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed')),
    attempts        integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error      text,
    sent_at         timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX notifications_outbox ON notifications (status, next_attempt_at) WHERE status = 'queued';

CREATE TABLE maintenance_windows (
    id         text PRIMARY KEY,
    title      text NOT NULL,
    domain_id  text REFERENCES domains (id) ON DELETE CASCADE,
    monitor_id text REFERENCES monitors (id) ON DELETE CASCADE,
    starts_at  timestamptz NOT NULL,
    ends_at    timestamptz NOT NULL,
    rrule      text,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);

CREATE TABLE status_pages (
    id         text PRIMARY KEY,
    slug       text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9-]{1,63}$'),
    title      text NOT NULL,
    groups     jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE jobs (
    id           bigserial PRIMARY KEY,
    kind         text NOT NULL,
    payload      jsonb NOT NULL DEFAULT '{}',
    run_at       timestamptz NOT NULL DEFAULT now(),
    locked_at    timestamptz,
    locked_by    text,
    attempts     integer NOT NULL DEFAULT 0,
    max_attempts integer NOT NULL DEFAULT 5,
    last_error   text,
    completed_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX jobs_poll ON jobs (run_at) WHERE completed_at IS NULL AND locked_at IS NULL;
CREATE INDEX jobs_payload ON jobs (kind, payload) WHERE completed_at IS NULL;
CREATE INDEX jobs_kind ON jobs (kind, completed_at);

CREATE TABLE events (
    id           bigserial PRIMARY KEY,
    type         text NOT NULL,
    subject_type text NOT NULL,
    subject_id   text NOT NULL,
    data         jsonb NOT NULL DEFAULT '{}',
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX events_subject ON events (subject_type, subject_id, created_at DESC);
CREATE INDEX events_type ON events (type, created_at DESC);

-- +goose Down
DROP TABLE events;
DROP TABLE jobs;
DROP TABLE status_pages;
DROP TABLE maintenance_windows;
DROP TABLE notifications;
DROP TABLE notification_channels;
DROP TABLE incident_events;
DROP TABLE incidents;
DROP TABLE check_rollups;
DROP TABLE check_results;
DROP TABLE monitors;
DROP TABLE domain_changes;
DROP TABLE domain_snapshots;
DROP TABLE domains;
DROP TABLE settings;
DROP TABLE api_keys;
DROP TABLE sessions;
DROP TABLE users;
