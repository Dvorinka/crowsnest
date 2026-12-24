-- +goose Up
CREATE TABLE metric_alert_series (
    rule_id          text NOT NULL REFERENCES metric_alert_rules (id) ON DELETE CASCADE,
    project_id       text NOT NULL REFERENCES project (id) ON DELETE CASCADE,
    fingerprint      text NOT NULL,
    labels           jsonb NOT NULL DEFAULT '{}'::jsonb,
    state            text NOT NULL DEFAULT 'inactive' CHECK (state IN ('inactive', 'pending', 'firing')),
    pending_since    timestamptz,
    firing_since     timestamptz,
    last_eval_at     timestamptz,
    last_value       double precision,
    last_error       text NOT NULL DEFAULT '',
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (rule_id, fingerprint)
);
CREATE INDEX metric_alert_series_project_rule_idx ON metric_alert_series (project_id, rule_id);

-- +goose Down
DROP TABLE metric_alert_series;
