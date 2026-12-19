-- Screenshots (v0.4): captured homepage screenshots per domain via chromedp,
-- stored in PostgreSQL so metadata and image share the same lifecycle.

-- +goose Up
CREATE TABLE screenshots (
    id          text PRIMARY KEY,
    domain_id   text NOT NULL REFERENCES domains(id) ON DELETE CASCADE,
    url         text NOT NULL,
    png         bytea NOT NULL,
    width       int NOT NULL DEFAULT 1280,
    height      int NOT NULL DEFAULT 800,
    captured_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX screenshots_domain ON screenshots (domain_id, captured_at DESC, id DESC);

-- +goose Down
DROP TABLE screenshots;
