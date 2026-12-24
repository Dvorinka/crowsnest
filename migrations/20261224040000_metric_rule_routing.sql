-- +goose Up
ALTER TABLE notification_rules DROP CONSTRAINT IF EXISTS notification_rules_match_type_check;
ALTER TABLE notification_rules
    ADD CONSTRAINT notification_rules_match_type_check
    CHECK (match_type IN ('all', 'tag', 'domain', 'monitor', 'metric'));

-- +goose Down
DELETE FROM notification_rules WHERE match_type = 'metric';
ALTER TABLE notification_rules DROP CONSTRAINT IF EXISTS notification_rules_match_type_check;
ALTER TABLE notification_rules
    ADD CONSTRAINT notification_rules_match_type_check
    CHECK (match_type IN ('all', 'tag', 'domain', 'monitor'));
