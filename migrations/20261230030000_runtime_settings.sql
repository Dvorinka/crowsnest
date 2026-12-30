-- Instance runtime setting overrides managed from Settings, CLI and MCP.
-- Values are sealed at rest with CROWSNEST_SECRET_KEY (AES-256-GCM).
-- +goose Up
CREATE TABLE runtime_settings (
    key          text PRIMARY KEY,
    sealed_value text NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    updated_by   text NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE runtime_settings;
