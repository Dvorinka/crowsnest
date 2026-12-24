-- +goose Up
CREATE TABLE hosts (
    id              text PRIMARY KEY,
    project_id      text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    entity_id       text NOT NULL DEFAULT '',
    name            text NOT NULL,
    hostname        text NOT NULL DEFAULT '',
    role            text NOT NULL DEFAULT '',
    source          text NOT NULL DEFAULT 'agent' CHECK (source IN ('agent', 'beszel', 'proxmox')),
    source_id       text NOT NULL DEFAULT '',
    token_hash      bytea,
    token_prefix    text NOT NULL DEFAULT '',
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('up', 'warn', 'down', 'off', 'pending')),
    os              text NOT NULL DEFAULT '',
    arch            text NOT NULL DEFAULT '',
    kernel          text NOT NULL DEFAULT '',
    cores           integer NOT NULL DEFAULT 0,
    memory_bytes    bigint NOT NULL DEFAULT 0,
    uptime_seconds  bigint NOT NULL DEFAULT 0,
    agent_version   text NOT NULL DEFAULT '',
    region          text NOT NULL DEFAULT '',
    labels          jsonb NOT NULL DEFAULT '{}'::jsonb,
    latest_metrics  jsonb NOT NULL DEFAULT '{}'::jsonb,
    last_seen_at    timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);
CREATE UNIQUE INDEX hosts_project_source_id_idx ON hosts (project_id, source, source_id) WHERE source_id <> '';
CREATE UNIQUE INDEX hosts_token_hash_idx ON hosts (token_hash) WHERE token_hash IS NOT NULL;
CREATE INDEX hosts_project_status_idx ON hosts (project_id, status);

CREATE TABLE host_containers (
    id                       text PRIMARY KEY,
    project_id               text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    host_id                  text NOT NULL REFERENCES hosts (id) ON DELETE CASCADE,
    entity_id                text NOT NULL DEFAULT '',
    container_id             text NOT NULL,
    name                     text NOT NULL,
    image                    text NOT NULL DEFAULT '',
    runtime                  text NOT NULL DEFAULT 'docker',
    state                    text NOT NULL DEFAULT 'running',
    health                   text NOT NULL DEFAULT '',
    restarts                 integer NOT NULL DEFAULT 0,
    cpu_percent              double precision NOT NULL DEFAULT 0,
    memory_bytes             bigint NOT NULL DEFAULT 0,
    memory_limit_bytes       bigint NOT NULL DEFAULT 0,
    net_rx_bytes_per_sec     double precision NOT NULL DEFAULT 0,
    net_tx_bytes_per_sec     double precision NOT NULL DEFAULT 0,
    block_read_bytes_per_sec double precision NOT NULL DEFAULT 0,
    block_write_bytes_per_sec double precision NOT NULL DEFAULT 0,
    labels                   jsonb NOT NULL DEFAULT '{}'::jsonb,
    last_seen_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (host_id, container_id)
);
CREATE INDEX host_containers_project_host_idx ON host_containers (project_id, host_id);

CREATE TABLE proxmox_connections (
    id                    text PRIMARY KEY,
    project_id            text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    name                  text NOT NULL,
    origin                text NOT NULL,
    monitor_token_env     text NOT NULL,
    action_token_env      text NOT NULL DEFAULT '',
    ca_cert_pem           text NOT NULL DEFAULT '',
    allowed_vmids         integer[] NOT NULL DEFAULT '{}',
    allowed_pool          text NOT NULL DEFAULT '',
    actions_enabled       boolean NOT NULL DEFAULT false,
    allowed_actions       text[] NOT NULL DEFAULT '{}',
    action_guest_vmids    integer[] NOT NULL DEFAULT '{}',
    poll_interval_seconds integer NOT NULL DEFAULT 30,
    last_poll_at          timestamptz,
    last_error            text NOT NULL DEFAULT '',
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, name)
);

CREATE TABLE proxmox_guests (
    id               text PRIMARY KEY,
    project_id       text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    connection_id    text NOT NULL REFERENCES proxmox_connections (id) ON DELETE CASCADE,
    host_id          text REFERENCES hosts (id) ON DELETE SET NULL,
    entity_id        text NOT NULL DEFAULT '',
    kind             text NOT NULL DEFAULT 'lxc',
    vmid             integer NOT NULL,
    name             text NOT NULL,
    node             text NOT NULL,
    status           text NOT NULL DEFAULT 'unknown' CHECK (status IN ('running', 'stopped', 'unavailable', 'stale', 'retired', 'unknown')),
    cpus             double precision NOT NULL DEFAULT 0,
    cpu_ratio        double precision NOT NULL DEFAULT 0,
    memory_bytes     bigint NOT NULL DEFAULT 0,
    max_memory_bytes bigint NOT NULL DEFAULT 0,
    swap_bytes       bigint NOT NULL DEFAULT 0,
    max_swap_bytes   bigint NOT NULL DEFAULT 0,
    disk_bytes       bigint NOT NULL DEFAULT 0,
    max_disk_bytes   bigint NOT NULL DEFAULT 0,
    disk_scope       text NOT NULL DEFAULT 'rootfs',
    net_in_rate      double precision,
    net_out_rate     double precision,
    disk_read_rate   double precision,
    disk_write_rate  double precision,
    uptime_seconds   bigint NOT NULL DEFAULT 0,
    last_sample_at   timestamptz,
    retired_at       timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (connection_id, kind, vmid)
);
CREATE INDEX proxmox_guests_project_conn_idx ON proxmox_guests (project_id, connection_id);

CREATE TABLE proxmox_tasks (
    id            text PRIMARY KEY,
    project_id    text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    connection_id text NOT NULL REFERENCES proxmox_connections (id) ON DELETE CASCADE,
    guest_id      text NOT NULL REFERENCES proxmox_guests (id) ON DELETE CASCADE,
    request_key   text NOT NULL DEFAULT '',
    actor_id      text NOT NULL,
    actor_email   text NOT NULL DEFAULT '',
    action        text NOT NULL CHECK (action IN ('start', 'shutdown', 'reboot')),
    task_node     text NOT NULL DEFAULT '',
    upid          text NOT NULL DEFAULT '',
    state         text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'running', 'succeeded', 'failed', 'denied', 'unknown')),
    outcome       text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    finished_at   timestamptz
);
CREATE UNIQUE INDEX proxmox_tasks_request_key_idx ON proxmox_tasks (guest_id, request_key) WHERE request_key <> '';
CREATE UNIQUE INDEX proxmox_tasks_inflight_idx ON proxmox_tasks (guest_id) WHERE state IN ('pending', 'running');

-- +goose Down
DROP TABLE proxmox_tasks;
DROP TABLE proxmox_guests;
DROP TABLE proxmox_connections;
DROP TABLE host_containers;
DROP TABLE hosts;
