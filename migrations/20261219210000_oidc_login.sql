-- OIDC login (v1.0): link external identity providers to local accounts.

-- +goose Up
ALTER TABLE users ADD COLUMN oidc_subject text;
CREATE UNIQUE INDEX users_oidc_subject_idx ON users (oidc_subject) WHERE oidc_subject IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS users_oidc_subject_idx;
ALTER TABLE users DROP COLUMN oidc_subject;
