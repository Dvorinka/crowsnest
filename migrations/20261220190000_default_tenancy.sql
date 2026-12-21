-- Default workspace/project tenancy foundation (v1.1).
-- Project-owned entity and telemetry rows use project_id. Shared operational
-- configuration, queues, and audit rows use workspace_id. Users, sessions,
-- settings, and notification_routing_imports remain global/user-scoped.
-- Defaults keep pre-tenancy INSERT statements compatible until the middleware
-- and store tenancy migration lands; existing rows are backfilled explicitly.

-- +goose Up
CREATE TABLE workspace (
    id   text PRIMARY KEY,
    name text NOT NULL,
    slug text NOT NULL UNIQUE
);

CREATE TABLE workspace_member (
    workspace_id text NOT NULL REFERENCES workspace (id) ON DELETE CASCADE,
    user_id      text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role         text NOT NULL CHECK (role IN ('owner', 'admin', 'member', 'viewer')),
    PRIMARY KEY (workspace_id, user_id)
);

CREATE TABLE project (
    id              text PRIMARY KEY,
    workspace_id    text NOT NULL REFERENCES workspace (id) ON DELETE CASCADE,
    name            text NOT NULL,
    slug            text NOT NULL UNIQUE,
    ingest_key_hash bytea,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE project_module (
    project_id    text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    module        text NOT NULL CHECK (module IN ('uptime', 'domains', 'status_pages', 'hosts', 'metrics', 'logs', 'traces', 'issues', 'sessions', 'analytics', 'inbox')),
    enabled       boolean NOT NULL DEFAULT false,
    settings      jsonb NOT NULL DEFAULT '{}'::jsonb,
    retention_days integer,
    PRIMARY KEY (project_id, module)
);

CREATE INDEX workspace_member_user_id_idx ON workspace_member (user_id);
CREATE INDEX project_workspace_id_idx ON project (workspace_id);
CREATE INDEX project_module_enabled_idx ON project_module (project_id, enabled);

INSERT INTO workspace (id, name, slug)
SELECT
    'ws_default',
    COALESCE(NULLIF(btrim(s.org_name), ''), 'crowsnest'),
    COALESCE(
        NULLIF(lower(trim(both '-' from regexp_replace(lower(s.org_name), '[^a-z0-9]+', '-', 'g'))), ''),
        'workspace'
    )
FROM (
    SELECT COALESCE((SELECT org_name FROM settings WHERE id = 1), 'crowsnest') AS org_name
) AS s;

INSERT INTO project (id, workspace_id, name, slug)
VALUES ('proj_default', 'ws_default', 'Production site', 'production-site');

INSERT INTO workspace_member (workspace_id, user_id, role)
SELECT 'ws_default', id, role FROM users;

INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
SELECT
    'proj_default',
    modules.module,
    CASE modules.module
        WHEN 'domains' THEN EXISTS (SELECT 1 FROM domains)
        WHEN 'uptime' THEN EXISTS (SELECT 1 FROM monitors)
        WHEN 'status_pages' THEN EXISTS (SELECT 1 FROM status_pages)
        ELSE false
    END,
    '{}'::jsonb,
    COALESCE((SELECT retention_days FROM settings WHERE id = 1), 90)
FROM (
    VALUES
        ('uptime'), ('domains'), ('status_pages'), ('hosts'), ('metrics'),
        ('logs'), ('traces'), ('issues'), ('sessions'), ('analytics'), ('inbox')
) AS modules(module);

-- Project-scoped: domains.

ALTER TABLE domains ADD COLUMN project_id text;
UPDATE domains SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE domains ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE domains ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE domains
    ADD CONSTRAINT domains_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX domains_project_id_idx ON domains (project_id, name);

-- Project-scoped: domain_snapshots.

ALTER TABLE domain_snapshots ADD COLUMN project_id text;
UPDATE domain_snapshots SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE domain_snapshots ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE domain_snapshots ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE domain_snapshots
    ADD CONSTRAINT domain_snapshots_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX domain_snapshots_project_id_idx ON domain_snapshots (project_id, domain_id, section, fetched_at DESC);

-- Project-scoped: domain_changes.

ALTER TABLE domain_changes ADD COLUMN project_id text;
UPDATE domain_changes SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE domain_changes ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE domain_changes ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE domain_changes
    ADD CONSTRAINT domain_changes_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX domain_changes_project_id_idx ON domain_changes (project_id, domain_id, confirmed_at DESC);

-- Project-scoped: monitors.

ALTER TABLE monitors ADD COLUMN project_id text;
UPDATE monitors SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE monitors ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE monitors ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE monitors
    ADD CONSTRAINT monitors_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX monitors_project_id_idx ON monitors (project_id, next_run_at);

-- Project-scoped: check_results.

ALTER TABLE check_results ADD COLUMN project_id text;
UPDATE check_results SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE check_results ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE check_results ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE check_results
    ADD CONSTRAINT check_results_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX check_results_project_id_idx ON check_results (project_id, monitor_id, created_at DESC);

-- Project-scoped: check_rollups.

ALTER TABLE check_rollups ADD COLUMN project_id text;
UPDATE check_rollups SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE check_rollups ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE check_rollups ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE check_rollups
    ADD CONSTRAINT check_rollups_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX check_rollups_project_id_idx ON check_rollups (project_id, monitor_id, day);

-- Project-scoped: incidents.

ALTER TABLE incidents ADD COLUMN project_id text;
UPDATE incidents SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE incidents ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE incidents ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE incidents
    ADD CONSTRAINT incidents_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX incidents_project_id_idx ON incidents (project_id, monitor_id, started_at DESC);

-- Project-scoped: incident_events.

ALTER TABLE incident_events ADD COLUMN project_id text;
UPDATE incident_events SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE incident_events ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE incident_events ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE incident_events
    ADD CONSTRAINT incident_events_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX incident_events_project_id_idx ON incident_events (project_id, incident_id, created_at);

-- Project-scoped: maintenance_windows.

ALTER TABLE maintenance_windows ADD COLUMN project_id text;
UPDATE maintenance_windows SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE maintenance_windows ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE maintenance_windows ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE maintenance_windows
    ADD CONSTRAINT maintenance_windows_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX maintenance_windows_project_id_idx ON maintenance_windows (project_id, starts_at, ends_at);

-- Project-scoped: status_pages.

ALTER TABLE status_pages ADD COLUMN project_id text;
UPDATE status_pages SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE status_pages ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE status_pages ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE status_pages
    ADD CONSTRAINT status_pages_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX status_pages_project_id_idx ON status_pages (project_id, slug);

-- Project-scoped: subdomains.

ALTER TABLE subdomains ADD COLUMN project_id text;
UPDATE subdomains SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE subdomains ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE subdomains ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE subdomains
    ADD CONSTRAINT subdomains_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX subdomains_project_id_idx ON subdomains (project_id, domain_id);

-- Project-scoped: screenshots.

ALTER TABLE screenshots ADD COLUMN project_id text;
UPDATE screenshots SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE screenshots ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE screenshots ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE screenshots
    ADD CONSTRAINT screenshots_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX screenshots_project_id_idx ON screenshots (project_id, domain_id, captured_at DESC, id DESC);

-- Project-scoped: monitor_tags.

ALTER TABLE monitor_tags ADD COLUMN project_id text;
UPDATE monitor_tags SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE monitor_tags ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE monitor_tags ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE monitor_tags
    ADD CONSTRAINT monitor_tags_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX monitor_tags_project_id_idx ON monitor_tags (project_id, name);

-- Project-scoped: monitor_groups.

ALTER TABLE monitor_groups ADD COLUMN project_id text;
UPDATE monitor_groups SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE monitor_groups ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE monitor_groups ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE monitor_groups
    ADD CONSTRAINT monitor_groups_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX monitor_groups_project_id_idx ON monitor_groups (project_id, name);

-- Project-scoped: monitor_tag_links.

ALTER TABLE monitor_tag_links ADD COLUMN project_id text;
UPDATE monitor_tag_links SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE monitor_tag_links ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE monitor_tag_links ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE monitor_tag_links
    ADD CONSTRAINT monitor_tag_links_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX monitor_tag_links_project_id_idx ON monitor_tag_links (project_id, monitor_id, tag_id);

-- Project-scoped: monitor_group_links.

ALTER TABLE monitor_group_links ADD COLUMN project_id text;
UPDATE monitor_group_links SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE monitor_group_links ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE monitor_group_links ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE monitor_group_links
    ADD CONSTRAINT monitor_group_links_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX monitor_group_links_project_id_idx ON monitor_group_links (project_id, monitor_id, group_id);

-- Project-scoped: monitor_notification_links.

ALTER TABLE monitor_notification_links ADD COLUMN project_id text;
UPDATE monitor_notification_links SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE monitor_notification_links ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE monitor_notification_links ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE monitor_notification_links
    ADD CONSTRAINT monitor_notification_links_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX monitor_notification_links_project_id_idx ON monitor_notification_links (project_id, monitor_id, channel_id);

-- Project-scoped: maintenance_window_monitor_links.

ALTER TABLE maintenance_window_monitor_links ADD COLUMN project_id text;
UPDATE maintenance_window_monitor_links SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE maintenance_window_monitor_links ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE maintenance_window_monitor_links ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE maintenance_window_monitor_links
    ADD CONSTRAINT maintenance_window_monitor_links_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX maintenance_window_monitor_links_project_id_idx ON maintenance_window_monitor_links (project_id, window_id, monitor_id);

-- Project-scoped: maintenance_window_status_page_links.

ALTER TABLE maintenance_window_status_page_links ADD COLUMN project_id text;
UPDATE maintenance_window_status_page_links SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE maintenance_window_status_page_links ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE maintenance_window_status_page_links ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE maintenance_window_status_page_links
    ADD CONSTRAINT maintenance_window_status_page_links_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX maintenance_window_status_page_links_project_id_idx ON maintenance_window_status_page_links (project_id, window_id, status_page_id);

-- Project-scoped: check_result_imports.

ALTER TABLE check_result_imports ADD COLUMN project_id text;
UPDATE check_result_imports SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE check_result_imports ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE check_result_imports ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE check_result_imports
    ADD CONSTRAINT check_result_imports_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX check_result_imports_project_id_idx ON check_result_imports (project_id, monitor_id);

-- Project-scoped: app_events.

ALTER TABLE app_events ADD COLUMN project_id text;
UPDATE app_events SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE app_events ALTER COLUMN project_id SET DEFAULT 'proj_default';
ALTER TABLE app_events ALTER COLUMN project_id SET NOT NULL;
ALTER TABLE app_events
    ADD CONSTRAINT app_events_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX app_events_project_id_idx ON app_events (project_id, ts DESC);

-- Workspace-scoped: api_keys.

ALTER TABLE api_keys ADD COLUMN workspace_id text;
UPDATE api_keys SET workspace_id = 'ws_default' WHERE workspace_id IS NULL;
ALTER TABLE api_keys ALTER COLUMN workspace_id SET DEFAULT 'ws_default';
ALTER TABLE api_keys ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE api_keys
    ADD CONSTRAINT api_keys_workspace_id_fk FOREIGN KEY (workspace_id) REFERENCES workspace (id) ON DELETE CASCADE;
CREATE INDEX api_keys_workspace_id_idx ON api_keys (workspace_id, user_id);

-- Workspace-scoped: notification_channels.

ALTER TABLE notification_channels ADD COLUMN workspace_id text;
UPDATE notification_channels SET workspace_id = 'ws_default' WHERE workspace_id IS NULL;
ALTER TABLE notification_channels ALTER COLUMN workspace_id SET DEFAULT 'ws_default';
ALTER TABLE notification_channels ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE notification_channels
    ADD CONSTRAINT notification_channels_workspace_id_fk FOREIGN KEY (workspace_id) REFERENCES workspace (id) ON DELETE CASCADE;
CREATE INDEX notification_channels_workspace_id_idx ON notification_channels (workspace_id, name);

-- Workspace-scoped: notification_rules.

ALTER TABLE notification_rules ADD COLUMN workspace_id text;
UPDATE notification_rules SET workspace_id = 'ws_default' WHERE workspace_id IS NULL;
ALTER TABLE notification_rules ALTER COLUMN workspace_id SET DEFAULT 'ws_default';
ALTER TABLE notification_rules ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE notification_rules
    ADD CONSTRAINT notification_rules_workspace_id_fk FOREIGN KEY (workspace_id) REFERENCES workspace (id) ON DELETE CASCADE;
CREATE INDEX notification_rules_workspace_id_idx ON notification_rules (workspace_id, event, enabled);

-- Workspace-scoped: notifications.

ALTER TABLE notifications ADD COLUMN workspace_id text;
UPDATE notifications SET workspace_id = 'ws_default' WHERE workspace_id IS NULL;
ALTER TABLE notifications ALTER COLUMN workspace_id SET DEFAULT 'ws_default';
ALTER TABLE notifications ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE notifications
    ADD CONSTRAINT notifications_workspace_id_fk FOREIGN KEY (workspace_id) REFERENCES workspace (id) ON DELETE CASCADE;
CREATE INDEX notifications_workspace_id_idx ON notifications (workspace_id, status, next_attempt_at);

-- Workspace-scoped: probes.

ALTER TABLE probes ADD COLUMN workspace_id text;
UPDATE probes SET workspace_id = 'ws_default' WHERE workspace_id IS NULL;
ALTER TABLE probes ALTER COLUMN workspace_id SET DEFAULT 'ws_default';
ALTER TABLE probes ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE probes
    ADD CONSTRAINT probes_workspace_id_fk FOREIGN KEY (workspace_id) REFERENCES workspace (id) ON DELETE CASCADE;
CREATE INDEX probes_workspace_id_idx ON probes (workspace_id, region);

-- Workspace-scoped: jobs.

ALTER TABLE jobs ADD COLUMN workspace_id text;
UPDATE jobs SET workspace_id = 'ws_default' WHERE workspace_id IS NULL;
ALTER TABLE jobs ALTER COLUMN workspace_id SET DEFAULT 'ws_default';
ALTER TABLE jobs ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE jobs
    ADD CONSTRAINT jobs_workspace_id_fk FOREIGN KEY (workspace_id) REFERENCES workspace (id) ON DELETE CASCADE;
CREATE INDEX jobs_workspace_id_idx ON jobs (workspace_id, run_at);

-- Workspace-scoped: events.

ALTER TABLE events ADD COLUMN workspace_id text;
UPDATE events SET workspace_id = 'ws_default' WHERE workspace_id IS NULL;
ALTER TABLE events ALTER COLUMN workspace_id SET DEFAULT 'ws_default';
ALTER TABLE events ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE events
    ADD CONSTRAINT events_workspace_id_fk FOREIGN KEY (workspace_id) REFERENCES workspace (id) ON DELETE CASCADE;
CREATE INDEX events_workspace_id_idx ON events (workspace_id, created_at DESC);

-- Workspace-scoped: mcp_write_receipts.

ALTER TABLE mcp_write_receipts ADD COLUMN workspace_id text;
UPDATE mcp_write_receipts SET workspace_id = 'ws_default' WHERE workspace_id IS NULL;
ALTER TABLE mcp_write_receipts ALTER COLUMN workspace_id SET DEFAULT 'ws_default';
ALTER TABLE mcp_write_receipts ALTER COLUMN workspace_id SET NOT NULL;
ALTER TABLE mcp_write_receipts
    ADD CONSTRAINT mcp_write_receipts_workspace_id_fk FOREIGN KEY (workspace_id) REFERENCES workspace (id) ON DELETE CASCADE;
CREATE INDEX mcp_write_receipts_workspace_id_idx ON mcp_write_receipts (workspace_id, created_at);

-- +goose Down
-- Dropping a scope column also drops its tenancy foreign key and index.
-- Existing v1.0 rows and all of their original columns remain in place.
ALTER TABLE domains DROP COLUMN project_id;
ALTER TABLE domain_snapshots DROP COLUMN project_id;
ALTER TABLE domain_changes DROP COLUMN project_id;
ALTER TABLE monitors DROP COLUMN project_id;
ALTER TABLE check_results DROP COLUMN project_id;
ALTER TABLE check_rollups DROP COLUMN project_id;
ALTER TABLE incidents DROP COLUMN project_id;
ALTER TABLE incident_events DROP COLUMN project_id;
ALTER TABLE maintenance_windows DROP COLUMN project_id;
ALTER TABLE status_pages DROP COLUMN project_id;
ALTER TABLE subdomains DROP COLUMN project_id;
ALTER TABLE screenshots DROP COLUMN project_id;
ALTER TABLE monitor_tags DROP COLUMN project_id;
ALTER TABLE monitor_groups DROP COLUMN project_id;
ALTER TABLE monitor_tag_links DROP COLUMN project_id;
ALTER TABLE monitor_group_links DROP COLUMN project_id;
ALTER TABLE monitor_notification_links DROP COLUMN project_id;
ALTER TABLE maintenance_window_monitor_links DROP COLUMN project_id;
ALTER TABLE maintenance_window_status_page_links DROP COLUMN project_id;
ALTER TABLE check_result_imports DROP COLUMN project_id;
ALTER TABLE app_events DROP COLUMN project_id;
ALTER TABLE api_keys DROP COLUMN workspace_id;
ALTER TABLE notification_channels DROP COLUMN workspace_id;
ALTER TABLE notification_rules DROP COLUMN workspace_id;
ALTER TABLE notifications DROP COLUMN workspace_id;
ALTER TABLE probes DROP COLUMN workspace_id;
ALTER TABLE jobs DROP COLUMN workspace_id;
ALTER TABLE events DROP COLUMN workspace_id;
ALTER TABLE mcp_write_receipts DROP COLUMN workspace_id;

DROP TABLE project_module;
DROP TABLE workspace_member;
DROP TABLE project;
DROP TABLE workspace;
