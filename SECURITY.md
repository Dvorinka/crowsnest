# Security policy

crowsnest makes outbound requests to user-supplied destinations and accepts
telemetry from external clients, so SSRF, redirect handling, DNS resolution,
authentication, session management, multi-project isolation, ingest parser
safety, and public status-page data exposure are all in scope.

## Supported versions

| Version | Supported |
|---|---|
| `1.3.x` | Yes |
| `< 1.3` | No (upgrade to the latest `1.3.x` release) |

Only the latest minor release line receives security fixes.

## Scope highlights

- Outbound requests and `internal/safenet/` private-target enforcement
- Authentication, cookie sessions, CSRF protections, OIDC fallback, and API key scoping
- Workspace, project, module, and token authorization boundaries across HTTP, MCP, agents, and ingest
- Protocol receivers (Sentry envelopes and source-map uploads, Prometheus Remote Write, OTLP/HTTP metrics, PostHog/Segment/webhook capture, Beszel agent handshake)
- Secret handling (tokens, DSNs, webhook targets, Proxmox environment references, notification configs)
- Public status pages, SVG badges, and ICS calendar feeds

## Reporting a vulnerability

Do not open public GitHub issues for security vulnerabilities.

Report privately through GitHub's
[security advisories](https://github.com/Dvorinka/crowsnest/security/advisories/new)
or by email to `info@tdvorak.dev`. Include the affected version, component,
reproduction steps, and impact if known. Do not include live production
credentials in your report.

Expect an initial acknowledgment within 3 working days. Coordinated disclosure
details and fix timelines will be shared in the private advisory thread.
