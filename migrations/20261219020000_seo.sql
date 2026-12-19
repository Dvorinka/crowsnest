-- SEO snapshot scheduling (v0.4): domains gain their own due column like
-- the other intel sections.

-- +goose Up
ALTER TABLE domains ADD COLUMN next_seo_at timestamptz NOT NULL DEFAULT now();

-- +goose Down
ALTER TABLE domains DROP COLUMN next_seo_at;
