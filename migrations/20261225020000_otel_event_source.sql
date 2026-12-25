-- +goose Up
-- Allow OTLP GenAI spans to copy gen_ai.* attributes into app_events.
ALTER TABLE app_events DROP CONSTRAINT IF EXISTS app_events_source_check;
ALTER TABLE app_events ADD CONSTRAINT app_events_source_check CHECK (source IN ('posthog', 'segment', 'http', 'webhook', 'otlp'));

-- +goose Down
ALTER TABLE app_events DROP CONSTRAINT IF EXISTS app_events_source_check;
ALTER TABLE app_events ADD CONSTRAINT app_events_source_check CHECK (source IN ('posthog', 'segment', 'http', 'webhook'));
