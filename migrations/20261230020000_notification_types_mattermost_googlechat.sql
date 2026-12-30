-- Mattermost and Google Chat notification channel kinds (E: notifications breadth).

-- +goose Up
ALTER TABLE notification_channels DROP CONSTRAINT notification_channels_kind_check;
ALTER TABLE notification_channels ADD CONSTRAINT notification_channels_kind_check
    CHECK (kind IN ('email', 'webhook', 'matrix', 'herald', 'webpush', 'mattermost', 'googlechat'));

-- +goose Down
DELETE FROM notification_channels WHERE kind IN ('mattermost', 'googlechat');
ALTER TABLE notification_channels DROP CONSTRAINT notification_channels_kind_check;
ALTER TABLE notification_channels ADD CONSTRAINT notification_channels_kind_check
    CHECK (kind IN ('email', 'webhook', 'matrix', 'herald', 'webpush'));
