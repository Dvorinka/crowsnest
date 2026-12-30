# Internal security and quality sweep (2026-12-30)

**This is an internal review by the coding agent on branch
`ui/daily-use-overhaul`, not an independent external security review.** The
independent reviewer remains an owner gate (v3.0-4 / roadmap hardening). Scope:
automated tools available on the workstation plus a manual review of the new
attack surfaces added on this branch.

## Automated tools run

Logs are under `~/.cache/crowsnest-work/security/` on the review host.

| Tool | Version/status | Result |
|---|---|---|
| `govulncheck ./...` | installed (`/home/linuxbrew/.linuxbrew/bin/govulncheck`) | **No vulnerabilities found** (exit 0) |
| `go vet ./...` | Go 1.27.5 | clean (see final gate log) |
| `staticcheck ./...` | installed | exit 1; 85 lines of pre-existing style/unused/deprecation findings (no SA security findings); fixed 3 real logic issues listed below |
| `semgrep scan --config p/golang --config p/security-audit` | installed | 24 findings, all triaged as false positives or accepted design (details below) |
| `gitleaks detect --no-git --source .` | installed | 13 hits, all test fixtures or documentation placeholder tokens (`cn_your_...`, `cni_your_...`, `01234567...`, `cn_tok12...`, `d16-latency-...`); no live credentials |
| `pnpm audit` (`web/`) | pnpm 12.26.0, network allowed | 1 moderate: `minimatch` >=11.0.0 <11.0.25 CPU DoS via `.>shadcn>ts-morph>@ts-morph/common>minimatch`; `shadcn` is a devDependency/build CLI, not shipped runtime code; no production dependency advisories |
| `gosec` | **not installed** | skipped and recorded |
| `trivy` | installed at `/usr/bin/trivy` | not run in this pass (container/image scan not part of the local gate); note as residual |
| `go test ./... -race -count=1` | scratch PostgreSQL 18 | final gate result recorded in [HANDOFF.md](../HANDOFF.md) |

### Semgrep triage

- `go.lang.security.audit.net.cookie-missing-secure` / `cookie-missing-httponly`
  (OIDC, auth, status-page unlock): cookies set `Secure` from
  `CROWSNEST_SECURE_COOKIES`/TLS/X-Forwarded-Proto via `useSecureCookies`; the
  CSRF cookie is intentionally readable by JS (`HttpOnly: false`, SameSite
  Strict) for the double-submit pattern. Accepted.
- `string-formatted-query` (`kuma_sqlite_tables.go`, `kuma_import.go`,
  `beszel_import.go`): identifier interpolation uses fixed decoder table lists
  or double-quote-escaped PocketBase collection names read from a read-only
  SQLite file; values are parameterized. No request input reaches the SQL
  string. Accepted with this note.
- `use-of-sha1` (`sentry_sourcemaps.go`, `flags/engine.go`): Sentry source-map
  checksums require SHA-1 and PostHog flag bucketing is specified as SHA-1
  long-hash; neither is used for passwords or signatures. Accepted.
- `math-random-used` (`agent/client.go`, `jobs/scheduler.go`,
  `work/proxmox.go`): jitter/spread only, not tokens. Accepted.
- Python dynamic URL / bind `0.0.0.0` (`scripts/d16-*.py`): local measurement
  scripts use fixed loopback scratch URLs and bind a temporary socket to pick
  a free port. Accepted.

### Staticcheck logic fixes

- `internal/intel/favicon.go`: write/close errors were shadowed, so a failed
  favicon write could be renamed into place. Now both errors are checked and
  the temp file is removed.
- `internal/metrics/otlp.go`: the histogram `sum` NaN guard ran after appending
  the sample; non-finite `_sum` samples are now skipped before append.
- `internal/work/soundings.go`: `break` inside `select` only left the select;
  replaced with `return` on context cancellation.

The remaining staticcheck output is unused/dead code, test-value warnings,
Go 1.26 deprecation notices for `crypto/ecdsa.PublicKey.X/Y` in
`internal/notify/webpush.go` (works today; migrate to `crypto/ecdh` when
touched), and style findings (error-string capitalisation, redundant
`fmt.Sprintf`). None were new security findings.

## Manual review of new attack surfaces

| Surface | Review outcome and fix |
|---|---|
| Settings API secrets / ENV writeback / symlink | Values are sealed at rest (AES-256-GCM), API never returns secret values (`nonSecretValue` returns nil), audit rows omit values, managed ENV writes use a per-file flock, 0600 temp file + fsync + rename, symlink refusal on read/apply and bounded backups. Hardened backup creation with `O_CREATE|O_EXCL` so a pre-created backup symlink cannot redirect the write. |
| Public status unlock / subscribe token links | Unlock cookie is HMAC-SHA256 scoped to page path, HttpOnly, 15 min, bcrypt password check; confirm token is random 24-byte base64url stored only as SHA-256, single use; unsubscribe token is HMAC over page + subscriber id; confirm/unsubscribe enforce module gate and project. **Fix:** added in-memory rate limits for unlock (10/min per IP and per IP+page) and subscribe (20/min per IP+page, 3 per 10 min per page+email) to stop bcrypt brute force and confirmation-email bombing. Tests: `TestPublicStatusUnlockAndSubscribeAreRateLimited`. |
| Status-page custom CSS sanitization | Sanitizer strips controls/angle brackets/comments, drops declarations containing `@import`, `url(`, `javascript:`, `vbscript:`, `expression(`, `behavior:`, `-moz-binding` and enforces 20 KiB. **Fix:** CSS escape sequences (`u\72 l(...)`) could spell forbidden tokens after browser decoding, and `image-set(` can fetch without `url(`. Sanitizer now drops any declaration containing a backslash and also blocks `image-set(`, `-webkit-image-set(` and `cross-fade(`. Tests added in `internal/statuspage/css_test.go`. It remains a denylist over CSS text, not a full CSS parser; custom CSS is intended for colors/typography, not arbitrary stylesheets. |
| Flags decide exposure / ingest key scopes | `/ingest/posthog/decide` and `/flags` require a `cni_` events ingest key or project-bound `cn_` key with `events:write`, verify the project-bound module `flags`, evaluate only the resolved project's flags, record first exposure per distinct id, and return empty flags for absent/foreign tokens; invalid crowsnest keys are 401. Flag CRUD/import require `flags:write` + workspace write role and project write; import validates entries, caps body/entry count, and reports unsupported constructs instead of broadening flags. No finding. |
| Telemetry copy | `POST /telemetry/copy` requires owner/admin, `settings:write` and a resolved project; all source queries bind `project_id`; checkpoints only advance after a successful ClickHouse write; dry-run writes nothing; errors are explicit 400/503 without secrets. SQL console stays read-only via a dedicated read-only ClickHouse connection and audits statements with secret redaction. No finding. |
| Cloudflare token storage | Token encrypted with AES-256-GCM using SHA-256 of `CROWSNEST_SECRET_KEY`, nonce random per write; API exposes only a hint and API base; writes require owner/admin and project write; decryption errors return generic errors. No finding. |
| SNMP / NTP / browser checks SSRF and timeouts | All three parse targets strictly and dial through `safenet.Dialer` (DNS answers checked against private/reserved ranges unless `CROWSNEST_ALLOW_PRIVATE_TARGETS` is explicitly enabled). NTP/SNMP use monitor context deadlines and connection deadlines; browser runs Chromium against a loopback proxy that dials via safenet and disables host resolver/QUIC/WebRTC leaks, with context-bound cleanup. Browser target requires absolute http(s) URL without userinfo. No finding. |
| OIDC / session | State and nonce are random 32-byte values pinned to HttpOnly SameSite=Lax cookies, single-use server-side state with 10-minute expiry, ID token verified with the provider's verifier, account auto-link only when `email_verified` is true, sessions are random tokens stored as hashes with HttpOnly SameSite=Lax cookies and CSRF cookie SameSite=Strict. **Fix:** `next` on `/auth/oidc/start` was passed through to the post-login redirect, allowing an external open redirect. Added `safeOIDCNext` (same-origin path only; absolute, protocol-relative and backslash forms fall back to `/`) with `TestSafeOIDCNextRejectsExternalAndMalformedRedirects`. |

## Residual risks and owner gates

- No independent external security review has been performed; this document
  is an internal pass only.
- Public status rate limiters and OIDC state are in-memory per server process.
  Multi-replica deployments would need shared guards; the OIDC state map is
  bounded only by TTL/GC and could be spammed by unauthenticated start
  requests (low impact memory growth). A shared limiter is the upgrade path.
- Custom CSS sanitization is a denylist; a full CSS AST/allowlist would be
  stricter. Content Security Policy on the public status page is not
  independently verified in this pass (`X-Frame-Options: DENY` and
  `X-Content-Type-Options: nosniff` are set globally).
- OIDC flows have no full local IdP integration test in this pass; only the
  redirect sanitizer and existing implementation review.
- `minimatch` moderate advisory in dev-only `shadcn` tooling should be
  cleared by a lockfile refresh when the upstream CLI updates.
- `trivy` image/filesystem scan and `gosec` were not part of this sweep
  (`gosec` unavailable, `trivy` not run); rerun them on any release image.
- Container-level security (read-only rootfs, capabilities, network policy)
  and the Helm/Compose hardening review are deployment concerns outside this
  application-code sweep.
