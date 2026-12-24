# Clean-room and attribution policy

crowsnest is an original MIT-licensed implementation. New files, features,
fixes, UI components, tests, and assets are written from scratch for crowsnest.
Do not copy source code, comments, identifiers, fixtures, or assets from
another project into this repository.

Compatibility with third-party formats and services is a feature, not a source
dependency. Sentry envelopes, Prometheus Remote Write and PromQL, OTLP/HTTP,
PostHog capture, Segment, Cloudflare and Proxmox APIs, DogStatsD, and the
Uptime Kuma and Beszel import formats plus the Beszel v0.21.2 agent protocol
are implemented with original crowsnest code from public specifications,
published documentation, and observed wire behavior. Product names appear only
to name the interoperability target.

## Dependencies

Standard Go modules and npm libraries remain normal dependencies and keep
their own licenses. [NOTICE](../NOTICE) records the dependencies and required
license texts that ship with crowsnest.

## Legacy rewrite policy

A finite set of early files were ported or adapted from permissive upstream
projects before this policy. Those files are being rewritten as original
crowsnest code. Until a rewrite lands, the file keeps a one-line source header
and the corresponding notice stays in [NOTICE](../NOTICE):

- Host agent, Beszel v0.21.2 compatibility, and PocketBase import files under
  `internal/agent/`, `internal/ingest/agentproto/`, `internal/api/beszel_*`,
  `internal/store/beszel.go`, `internal/intel/registration.go`, and
  `cmd/crowsnest/beszel_import.go`.
- Monitor checkers and Uptime Kuma import/notification compatibility:
  `internal/check/check.go`, `internal/api/kuma_import.go`, and
  `internal/api/kuma_notifications.go`.
- DogStatsD parser: `internal/agent/statsd/statsd.go`.
- Hosting basemap image under `web/public/maps/`.

When a rewrite lands, remove its source header and the corresponding NOTICE
entry in the same change. Do not add new ported code or new upstream project
references.
