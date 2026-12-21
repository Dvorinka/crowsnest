-- Persist project selection and API-key tenancy without changing existing rows.
-- A NULL api_keys.project_id represents a workspace-wide key for non-ingest
-- callers. Existing keys are assigned to the legacy default project so ingest
-- never has to guess a project.

-- +goose Up
ALTER TABLE users ADD COLUMN last_project_id text;
ALTER TABLE users
    ADD CONSTRAINT users_last_project_id_fk FOREIGN KEY (last_project_id) REFERENCES project (id) ON DELETE SET NULL;
CREATE INDEX users_last_project_id_idx ON users (last_project_id);

UPDATE users u
SET last_project_id = 'proj_default'
WHERE EXISTS (
    SELECT 1 FROM workspace_member wm
    WHERE wm.user_id = u.id AND wm.workspace_id = 'ws_default'
);

ALTER TABLE api_keys ADD COLUMN project_id text;
UPDATE api_keys SET project_id = 'proj_default' WHERE project_id IS NULL;
ALTER TABLE api_keys
    ADD CONSTRAINT api_keys_project_id_fk FOREIGN KEY (project_id) REFERENCES project (id) ON DELETE CASCADE;
CREATE INDEX api_keys_project_id_idx ON api_keys (project_id);
CREATE INDEX api_keys_workspace_project_idx ON api_keys (workspace_id, project_id);

-- +goose Down
DROP INDEX api_keys_workspace_project_idx;
DROP INDEX api_keys_project_id_idx;
ALTER TABLE api_keys DROP COLUMN project_id;
DROP INDEX users_last_project_id_idx;
ALTER TABLE users DROP COLUMN last_project_id;
