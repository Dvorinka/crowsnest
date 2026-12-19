-- +goose Up
ALTER TABLE monitors DROP CONSTRAINT monitors_type_check;
ALTER TABLE monitors ADD CONSTRAINT monitors_type_check
    CHECK (type IN ('http', 'keyword', 'json', 'tcp', 'ping', 'dns', 'tls', 'push', 'websocket', 'smtp'));

-- +goose Down
-- Refuse the rollback while monitor types unsupported by the old binary exist.
ALTER TABLE monitors DROP CONSTRAINT monitors_type_check;
ALTER TABLE monitors ADD CONSTRAINT monitors_type_check
    CHECK (type IN ('http', 'keyword', 'json', 'tcp', 'ping', 'dns', 'tls', 'push'));
