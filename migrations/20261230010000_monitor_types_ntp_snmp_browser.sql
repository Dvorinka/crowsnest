-- NTP, SNMP and real-browser monitor types (D: check type breadth).

-- +goose Up
ALTER TABLE monitors DROP CONSTRAINT monitors_type_check;
ALTER TABLE monitors ADD CONSTRAINT monitors_type_check
    CHECK (type IN ('http', 'keyword', 'json', 'tcp', 'ping', 'dns', 'tls', 'push', 'websocket', 'smtp', 'postgres', 'mysql', 'redis', 'grpc', 'mqtt', 'ntp', 'snmp', 'browser'));

-- +goose Down
ALTER TABLE monitors DROP CONSTRAINT monitors_type_check;
ALTER TABLE monitors ADD CONSTRAINT monitors_type_check
    CHECK (type IN ('http', 'keyword', 'json', 'tcp', 'ping', 'dns', 'tls', 'push', 'websocket', 'smtp', 'postgres', 'mysql', 'redis', 'grpc', 'mqtt'));
