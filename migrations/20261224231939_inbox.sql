-- +goose Up
-- v1.6 Inbox Lite: workspace customers, project conversations/messages,
-- routing rules, reply targets, inbound email addresses and the reply outbox.
-- Append-only.

CREATE TABLE customers (
  id            text PRIMARY KEY,
  workspace_id  text NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
  external_id   text NOT NULL DEFAULT '',
  email         text NOT NULL DEFAULT '',
  name          text NOT NULL DEFAULT '',
  company       text NOT NULL DEFAULT '',
  tier          text NOT NULL DEFAULT '',
  first_seen_at timestamptz NOT NULL DEFAULT now(),
  last_seen_at  timestamptz NOT NULL DEFAULT now(),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX customers_workspace_external_idx ON customers (workspace_id, external_id) WHERE external_id <> '';
CREATE INDEX customers_workspace_email_idx ON customers (workspace_id, email);

CREATE TABLE conversations (
  id                   text PRIMARY KEY,
  project_id           text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  customer_id          text NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
  subject              text NOT NULL,
  status               text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'waiting', 'resolved')),
  priority             text NOT NULL DEFAULT 'normal' CHECK (priority IN ('low', 'normal', 'high', 'urgent')),
  assignee_user_id     text REFERENCES users(id) ON DELETE SET NULL,
  team                 text NOT NULL DEFAULT '',
  channel              text NOT NULL DEFAULT 'api',
  labels               jsonb NOT NULL DEFAULT '[]'::jsonb,
  linked_issue_id      text REFERENCES issues(id) ON DELETE SET NULL,
  linked_incident_id   text REFERENCES incidents(id) ON DELETE SET NULL,
  context              jsonb NOT NULL DEFAULT '{}'::jsonb,
  last_message_at      timestamptz NOT NULL DEFAULT now(),
  last_customer_message_at timestamptz NOT NULL DEFAULT now(),
  resolved_at          timestamptz,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX conversations_project_status_idx ON conversations (project_id, status, last_message_at DESC);
CREATE INDEX conversations_project_assignee_idx ON conversations (project_id, assignee_user_id) WHERE assignee_user_id IS NOT NULL;
CREATE INDEX conversations_customer_idx ON conversations (customer_id);

CREATE TABLE messages (
  id                text PRIMARY KEY,
  project_id        text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  conversation_id   text NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
  author_kind       text NOT NULL CHECK (author_kind IN ('customer', 'member', 'system')),
  author_user_id    text REFERENCES users(id) ON DELETE SET NULL,
  author_name       text NOT NULL DEFAULT '',
  body              text NOT NULL,
  attachments       jsonb NOT NULL DEFAULT '[]'::jsonb,
  channel           text NOT NULL DEFAULT '',
  channel_message_id text NOT NULL DEFAULT '',
  in_reply_to       text NOT NULL DEFAULT '',
  created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX messages_conversation_idx ON messages (conversation_id, created_at, id);
CREATE UNIQUE INDEX messages_dedupe_idx ON messages (project_id, channel, channel_message_id) WHERE channel_message_id <> '';

CREATE TABLE routing_rules (
  id         text PRIMARY KEY,
  project_id text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  name       text NOT NULL,
  position   integer NOT NULL DEFAULT 0,
  conditions jsonb NOT NULL DEFAULT '{}'::jsonb,
  action     jsonb NOT NULL DEFAULT '{}'::jsonb,
  enabled    boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (project_id, name)
);
CREATE INDEX routing_rules_project_position_idx ON routing_rules (project_id, position, created_at);

CREATE TABLE reply_targets (
  id                 text PRIMARY KEY,
  project_id         text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  name               text NOT NULL,
  priority           text NOT NULL DEFAULT 'normal' CHECK (priority IN ('low', 'normal', 'high', 'urgent')),
  minutes_to_reply   integer NOT NULL CHECK (minutes_to_reply BETWEEN 1 AND 43200),
  minutes_to_resolve integer NOT NULL CHECK (minutes_to_resolve BETWEEN 1 AND 86400),
  business_hours     jsonb NOT NULL DEFAULT '{}'::jsonb,
  enabled            boolean NOT NULL DEFAULT true,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (project_id, name)
);
CREATE INDEX reply_targets_project_priority_idx ON reply_targets (project_id, priority);

CREATE TABLE inbox_addresses (
  id         text PRIMARY KEY,
  project_id text NOT NULL UNIQUE REFERENCES project(id) ON DELETE CASCADE,
  address    text NOT NULL UNIQUE,
  token_hash bytea NOT NULL UNIQUE,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE inbox_outbox (
  id              text PRIMARY KEY,
  project_id      text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  conversation_id text NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
  message_id      text NOT NULL UNIQUE REFERENCES messages(id) ON DELETE CASCADE,
  channel         text NOT NULL,
  recipient       text NOT NULL,
  subject         text NOT NULL DEFAULT '',
  body            text NOT NULL,
  status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'failed')),
  attempts        integer NOT NULL DEFAULT 0,
  last_error      text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  sent_at         timestamptz
);
CREATE INDEX inbox_outbox_project_status_idx ON inbox_outbox (project_id, status, created_at);

-- +goose Down
DROP TABLE IF EXISTS inbox_outbox;
DROP TABLE IF EXISTS inbox_addresses;
DROP INDEX IF EXISTS reply_targets_project_priority_idx;
DROP TABLE IF EXISTS reply_targets;
DROP INDEX IF EXISTS routing_rules_project_position_idx;
DROP TABLE IF EXISTS routing_rules;
DROP INDEX IF EXISTS messages_dedupe_idx;
DROP INDEX IF EXISTS messages_conversation_idx;
DROP TABLE IF EXISTS messages;
DROP INDEX IF EXISTS conversations_customer_idx;
DROP INDEX IF EXISTS conversations_project_assignee_idx;
DROP INDEX IF EXISTS conversations_project_status_idx;
DROP TABLE IF EXISTS conversations;
DROP INDEX IF EXISTS customers_workspace_email_idx;
DROP INDEX IF EXISTS customers_workspace_external_idx;
DROP TABLE IF EXISTS customers;
