# Clean-room and attribution policy

crowsnest is an original MIT-licensed implementation. Files, features, fixes,
UI components, tests, and assets are written from scratch for crowsnest. Do not
copy source code, comments, identifiers, fixtures, or assets from another
project into this repository.

Compatibility with third-party formats and services is a feature, not a source
dependency. Sentry envelopes, Prometheus Remote Write and PromQL, OTLP/HTTP,
PostHog capture, Segment, Cloudflare and Proxmox APIs, DogStatsD, and the
Uptime Kuma and Beszel import formats plus the Beszel v0.21.2 agent protocol
are implemented with original crowsnest code from public specifications,
published documentation, and observed wire behavior. Product names appear only
to name the interoperability target.

All earlier ported files and assets have been rewritten as original crowsnest
code; no legacy source headers or ported-file notices remain. Do not add new
ported code or restore upstream source attribution.

## Dependencies

Standard Go modules and npm libraries remain normal dependencies and keep
their own licenses. [NOTICE](../NOTICE) records the dependencies and required
license texts that ship with crowsnest.
