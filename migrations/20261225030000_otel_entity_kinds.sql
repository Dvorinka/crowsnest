-- +goose Up
-- Add rpc and http dependency entity kinds beside database and queue.
ALTER TABLE entities DROP CONSTRAINT IF EXISTS entities_kind_check;
ALTER TABLE entities ADD CONSTRAINT entities_kind_check CHECK (kind IN ('service', 'host', 'container', 'domain', 'monitor', 'environment', 'release', 'database', 'queue', 'rpc', 'http'));

-- +goose Down
UPDATE entities SET kind = 'service' WHERE kind IN ('rpc', 'http');
ALTER TABLE entities DROP CONSTRAINT IF EXISTS entities_kind_check;
ALTER TABLE entities ADD CONSTRAINT entities_kind_check CHECK (kind IN ('service', 'host', 'container', 'domain', 'monitor', 'environment', 'release', 'database', 'queue'));
