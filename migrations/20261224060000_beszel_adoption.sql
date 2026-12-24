-- +goose Up
-- A4c Beszel adoption: allow hosts to be looked up by their pinned Beszel
-- agent token (X-Token header) and store the agent fingerprint verified during
-- the CheckFingerprint handshake. Source: henrygd/beszel v0.21.2
-- internal/hub/agent_connect.go (fingerprints collection lookup by token).
ALTER TABLE hosts ADD COLUMN beszel_token_hash bytea;
ALTER TABLE hosts ADD COLUMN beszel_fingerprint text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX hosts_beszel_token_hash_idx ON hosts (beszel_token_hash) WHERE beszel_token_hash IS NOT NULL;

-- +goose Down
DROP INDEX hosts_beszel_token_hash_idx;
ALTER TABLE hosts DROP COLUMN beszel_fingerprint;
ALTER TABLE hosts DROP COLUMN beszel_token_hash;
