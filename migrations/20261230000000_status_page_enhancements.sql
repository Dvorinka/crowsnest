-- Status page enhancements: custom CSS, optional password/private gate and
-- subscribers with optional double opt-in. Append-only migration.

-- +goose Up
ALTER TABLE status_pages ADD COLUMN custom_css text NOT NULL DEFAULT '';
ALTER TABLE status_pages ADD COLUMN password_hash text NOT NULL DEFAULT '';
ALTER TABLE status_pages ADD COLUMN private boolean NOT NULL DEFAULT false;

CREATE TABLE status_page_subscribers (
    id                     text PRIMARY KEY,
    project_id             text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    status_page_id         text NOT NULL REFERENCES status_pages (id) ON DELETE CASCADE,
    email                  text NOT NULL,
    confirmed_at           timestamptz,
    confirm_token_hash     text NOT NULL DEFAULT '',
    unsubscribe_token_hash text NOT NULL DEFAULT '',
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (status_page_id, email)
);
CREATE INDEX status_page_subscribers_page_idx ON status_page_subscribers (status_page_id, created_at DESC);
CREATE INDEX status_page_subscribers_project_idx ON status_page_subscribers (project_id);

CREATE TABLE status_page_notifications (
    id             bigserial PRIMARY KEY,
    project_id     text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    status_page_id text NOT NULL REFERENCES status_pages (id) ON DELETE CASCADE,
    kind           text NOT NULL,
    subject_id     text NOT NULL,
    delivered      integer NOT NULL DEFAULT 0,
    skipped        integer NOT NULL DEFAULT 0,
    error          text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (status_page_id, kind, subject_id)
);
CREATE INDEX status_page_notifications_project_idx ON status_page_notifications (project_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS status_page_notifications;
DROP TABLE IF EXISTS status_page_subscribers;
ALTER TABLE status_pages DROP COLUMN private;
ALTER TABLE status_pages DROP COLUMN password_hash;
ALTER TABLE status_pages DROP COLUMN custom_css;
