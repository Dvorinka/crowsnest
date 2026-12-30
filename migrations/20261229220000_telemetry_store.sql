-- PostgreSQL-first telemetry store (D2): sessions index, product events,
-- persons/identity mappings, logs and traces. ClickHouse remains the optional
-- high-volume backend behind the same interface.

-- +goose Up
CREATE TABLE telemetry_sessions (
    project_id       text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    workspace_id     text NOT NULL DEFAULT '',
    session_id       text NOT NULL,
    distinct_id      text NOT NULL DEFAULT '',
    person_id        text NOT NULL DEFAULT '',
    started_at       timestamptz NOT NULL,
    ended_at         timestamptz NOT NULL,
    duration_ms      bigint NOT NULL DEFAULT 0,
    page_count       integer NOT NULL DEFAULT 0,
    click_count      integer NOT NULL DEFAULT 0,
    error_count      integer NOT NULL DEFAULT 0,
    rage_click_count integer NOT NULL DEFAULT 0,
    browser          text NOT NULL DEFAULT '',
    device           text NOT NULL DEFAULT '',
    country          text NOT NULL DEFAULT '',
    chunk_count      integer NOT NULL DEFAULT 0,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, session_id)
);
CREATE INDEX telemetry_sessions_project_started_idx ON telemetry_sessions (project_id, started_at DESC);
CREATE INDEX telemetry_sessions_project_distinct_idx ON telemetry_sessions (project_id, distinct_id);
CREATE INDEX telemetry_sessions_project_person_idx ON telemetry_sessions (project_id, person_id);

CREATE TABLE telemetry_product_events (
    project_id        text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    event_id          text NOT NULL,
    workspace_id      text NOT NULL DEFAULT '',
    ts                timestamptz NOT NULL,
    event             text NOT NULL,
    distinct_id       text NOT NULL DEFAULT '',
    person_id         text NOT NULL DEFAULT '',
    properties        jsonb NOT NULL DEFAULT '{}'::jsonb,
    source            text NOT NULL DEFAULT '',
    ingest_dedupe_token text NOT NULL DEFAULT '',
    received_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, event_id)
);
CREATE INDEX telemetry_product_events_project_ts_idx ON telemetry_product_events (project_id, ts DESC);
CREATE INDEX telemetry_product_events_project_event_ts_idx ON telemetry_product_events (project_id, event, ts DESC);
CREATE INDEX telemetry_product_events_project_person_idx ON telemetry_product_events (project_id, person_id, ts DESC);
CREATE INDEX telemetry_product_events_project_distinct_idx ON telemetry_product_events (project_id, distinct_id, ts DESC);
CREATE INDEX telemetry_product_events_props_idx ON telemetry_product_events USING gin (properties);

CREATE TABLE telemetry_persons (
    project_id    text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    person_id     text NOT NULL,
    properties    jsonb NOT NULL DEFAULT '{}'::jsonb,
    distinct_ids  text[] NOT NULL DEFAULT ARRAY[]::text[],
    first_seen_at timestamptz NOT NULL,
    last_seen_at  timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, person_id)
);
CREATE INDEX telemetry_persons_project_last_seen_idx ON telemetry_persons (project_id, last_seen_at DESC);

CREATE TABLE telemetry_person_distinct_ids (
    project_id    text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    distinct_id   text NOT NULL,
    person_id     text NOT NULL,
    first_seen_at timestamptz NOT NULL,
    last_seen_at  timestamptz NOT NULL,
    PRIMARY KEY (project_id, distinct_id)
);
CREATE INDEX telemetry_person_distinct_ids_project_person_idx ON telemetry_person_distinct_ids (project_id, person_id);

CREATE TABLE telemetry_logs (
    id                    bigserial PRIMARY KEY,
    project_id            text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    workspace_id          text NOT NULL DEFAULT '',
    ts                    timestamptz NOT NULL,
    trace_id              text NOT NULL DEFAULT '',
    span_id               text NOT NULL DEFAULT '',
    trace_flags           bigint NOT NULL DEFAULT 0,
    severity_text         text NOT NULL DEFAULT '',
    severity_number       integer NOT NULL DEFAULT 0,
    service_name          text NOT NULL DEFAULT '',
    body                  text NOT NULL DEFAULT '',
    resource_schema_url   text NOT NULL DEFAULT '',
    resource_attributes   jsonb NOT NULL DEFAULT '{}'::jsonb,
    scope_schema_url      text NOT NULL DEFAULT '',
    scope_name            text NOT NULL DEFAULT '',
    scope_version         text NOT NULL DEFAULT '',
    scope_attributes      jsonb NOT NULL DEFAULT '{}'::jsonb,
    log_attributes        jsonb NOT NULL DEFAULT '{}'::jsonb,
    entity_ids            text[] NOT NULL DEFAULT ARRAY[]::text[],
    ingest_dedupe_token   text NOT NULL DEFAULT '',
    received_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX telemetry_logs_project_ts_idx ON telemetry_logs (project_id, ts DESC);
CREATE INDEX telemetry_logs_project_severity_ts_idx ON telemetry_logs (project_id, lower(severity_text), ts DESC);
CREATE INDEX telemetry_logs_project_service_ts_idx ON telemetry_logs (project_id, service_name, ts DESC);
CREATE INDEX telemetry_logs_project_trace_idx ON telemetry_logs (project_id, trace_id);

CREATE TABLE telemetry_traces (
    project_id             text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    trace_id               text NOT NULL,
    span_id                text NOT NULL,
    workspace_id           text NOT NULL DEFAULT '',
    ts                     timestamptz NOT NULL,
    parent_span_id         text NOT NULL DEFAULT '',
    trace_state            text NOT NULL DEFAULT '',
    span_name              text NOT NULL DEFAULT '',
    span_kind              text NOT NULL DEFAULT '',
    effective_kind         text NOT NULL DEFAULT '',
    service_name           text NOT NULL DEFAULT '',
    resource_attributes    jsonb NOT NULL DEFAULT '{}'::jsonb,
    scope_name             text NOT NULL DEFAULT '',
    scope_version          text NOT NULL DEFAULT '',
    span_attributes        jsonb NOT NULL DEFAULT '{}'::jsonb,
    duration_ns            bigint NOT NULL DEFAULT 0,
    status_code            text NOT NULL DEFAULT '',
    status_message         text NOT NULL DEFAULT '',
    events                 jsonb NOT NULL DEFAULT '[]'::jsonb,
    links                  jsonb NOT NULL DEFAULT '[]'::jsonb,
    entity_ids             text[] NOT NULL DEFAULT ARRAY[]::text[],
    dependency_type        text NOT NULL DEFAULT '',
    dependency_system      text NOT NULL DEFAULT '',
    dependency_target      text NOT NULL DEFAULT '',
    dependency_entity_id   text NOT NULL DEFAULT '',
    ingest_dedupe_token    text NOT NULL DEFAULT '',
    received_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, trace_id, span_id)
);
CREATE INDEX telemetry_traces_project_ts_idx ON telemetry_traces (project_id, ts DESC);
CREATE INDEX telemetry_traces_project_service_ts_idx ON telemetry_traces (project_id, service_name, ts DESC);
CREATE INDEX telemetry_traces_project_trace_idx ON telemetry_traces (project_id, trace_id, ts);
CREATE INDEX telemetry_traces_project_dependency_idx ON telemetry_traces (project_id, dependency_target, ts DESC);
CREATE INDEX telemetry_traces_project_status_idx ON telemetry_traces (project_id, status_code, ts DESC);

-- +goose Down
DROP TABLE IF EXISTS telemetry_traces;
DROP TABLE IF EXISTS telemetry_logs;
DROP TABLE IF EXISTS telemetry_person_distinct_ids;
DROP TABLE IF EXISTS telemetry_persons;
DROP TABLE IF EXISTS telemetry_product_events;
DROP TABLE IF EXISTS telemetry_sessions;
