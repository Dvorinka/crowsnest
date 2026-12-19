-- Subdomain discovery (v0.4): discovered subdomains per domain from CT logs
-- and DNS enumeration, so the domain report shows the full attack surface.

-- +goose Up
CREATE TABLE subdomains (
    id          text PRIMARY KEY,
    domain_id   text NOT NULL REFERENCES domains(id) ON DELETE CASCADE,
    subdomain   text NOT NULL,
    source      text NOT NULL,          -- 'ct' or 'dns'
    ip          inet,
    first_seen  timestamptz NOT NULL DEFAULT now(),
    last_seen   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX subdomains_domain ON subdomains (domain_id);
CREATE UNIQUE INDEX subdomains_unique ON subdomains (domain_id, lower(subdomain));

-- +goose Down
DROP INDEX IF EXISTS subdomains_unique;
DROP INDEX IF EXISTS subdomains_domain;
DROP TABLE subdomains;
