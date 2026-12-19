-- +goose Up
CREATE TABLE notification_rules (
    id           text PRIMARY KEY,
    name         text NOT NULL,
    event        text NOT NULL CHECK (event IN ('down', 'expiry', 'change')),
    match_type   text NOT NULL CHECK (match_type IN ('all', 'tag', 'domain', 'monitor')),
    match_value  text NOT NULL DEFAULT '',
    channel_id   text NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
    enabled      boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX notification_rules_event ON notification_rules (event, enabled);
CREATE INDEX notification_rules_channel ON notification_rules (channel_id);

-- +goose Down
DROP TABLE notification_rules;
