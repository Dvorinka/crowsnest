-- Probe mode (v0.4): distributed uptime checking over WebSocket.
-- Probes dial home, register with a region label, and run checks assigned
-- to that region. Monitors gain a region and quorum settings so a monitor
-- is down only when N of M regions agree.

-- +goose Up
CREATE TABLE probes (
    id         text PRIMARY KEY,
    region     text NOT NULL,
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX probes_region ON probes (region);
CREATE INDEX probes_last_seen ON probes (last_seen_at);

ALTER TABLE monitors ADD COLUMN region text;
ALTER TABLE monitors ADD COLUMN min_regions integer NOT NULL DEFAULT 1 CHECK (min_regions >= 1);
ALTER TABLE monitors ADD COLUMN required_regions integer NOT NULL DEFAULT 1 CHECK (required_regions >= 1);
CREATE INDEX monitors_region ON monitors (region);

-- +goose Down
ALTER TABLE monitors DROP COLUMN required_regions;
ALTER TABLE monitors DROP COLUMN min_regions;
ALTER TABLE monitors DROP COLUMN region;
DROP INDEX IF EXISTS monitors_region;
DROP INDEX IF EXISTS probes_last_seen;
DROP INDEX IF EXISTS probes_region;
DROP TABLE probes;
