-- +goose Up
-- v1.6 Inbox worker durability: deduplicated missed-target notices for
-- Home/alerts and retry metadata for outbox delivery.
-- Append-only.

CREATE TABLE inbox_miss_notices (
  id              text PRIMARY KEY,
  project_id      text NOT NULL REFERENCES project(id) ON DELETE CASCADE,
  conversation_id text NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
  kind            text NOT NULL CHECK (kind IN ('reply', 'resolve')),
  due_at          timestamptz NOT NULL,
  notified_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (conversation_id, kind, due_at)
);
CREATE INDEX inbox_miss_notices_project_idx ON inbox_miss_notices (project_id, notified_at DESC);

-- +goose Down
DROP INDEX IF EXISTS inbox_miss_notices_project_idx;
DROP TABLE IF EXISTS inbox_miss_notices;
