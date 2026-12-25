# crowsnest handoff

Updated: 2026-12-25. The [roadmap](ROADMAP.md) owns scope and acceptance and
the [execution guide](docs/completion-plan.md) owns slices A1 to A4.

## Current checkout and PR

- Branch: `feat/roadmap-v1.5-onward` in this worktree, PR
  [#3](https://github.com/Dvorinka/crowsnest/pull/3) against `main`.
- Base merge: `origin/main` merged at `1504cb8` with a merge commit. Main's
  clean-room versions of shared agent/importer/CSS/docs files were kept,
  `preview/` was removed, and the branch agent log-tail frame was re-applied.
- Follow-up commits on the branch:
  - `769b83f` fix ClickHouse read-only SQL test expected table count (8).
  - `b63f8dc` route source maps, chunks, attachments and their deletion
    through `internal/blobstore` (local default, S3-compatible adapter).
  - `63859c9` gate replay ingest on the `sessions` module and extend module
    gate coverage across new management routes.
  - `51bec5c` authenticated JSON GET ETag/304 plus one grouped query for host
    container counts.
  - `510dddf` domain source switches, source-unavailable snapshots, external
    dependency documentation, README/roadmap refresh, v1.3.1 upgrade test.
  - `f1081db` byte-level OTLP JSON ID normalization.
  - `51b6da0` Overview Watch layer chart, entity shared-axis timelines,
    Privacy deletion UI, replay player masking, lazy Czech catalogue and entry
    hooks split.
- Schema: 47 Postgres migrations (append-only, through
  `20261225070000_privacy_deletions.sql`) and 3 ClickHouse migrations.

## Verification

- `go build ./...`, targeted `go vet`, `go test ./internal/intel
  ./internal/telemetry ./cmd/crowsnest` and the focused `internal/api` tests
  listed in the PR pass with real Postgres on this checkout
  (`~/.cache/crowsnest-work/go-check.log`).
- `go test ./internal/testdb -run '^TestV131ToLatestUpgradePreservesData$'`
  passed: v1.3.1 schema seeded with data plus hosts upgraded through all 11
  branch migrations with rows preserved and new tables usable.
- `go test ./internal/testdb -count=1` passed earlier (fresh round trip and
  seeded upgrade suites) on the branch merge.
- `go test -tags chtest ./internal/telemetry -count=1` passed against
  ClickHouse 24.8 after fixing the stale table-count assertion.
- Web: `cd web && pnpm typecheck && pnpm test:browser-status && pnpm design &&
  pnpm build` passed (117/117 browser tests, design check clean). Entry chunk
  dropped from 120.50 kB (38.87 gzip) to 92.62 kB (30.47 gzip).
- Browser QA screenshots and the full local race gate are pending final
  verification in the PR/CI (see below).

## Known remaining gaps

- Log ingest p95 was 137.9 ms in the branch benchmark (baseline 200.3 ms,
  traces and Loki improved more than 60%). Byte-level OTLP JSON ID
  normalization landed; a fresh measured rerun on the same host is needed to
  report the new p95 honestly.
- Session replay blob retention: ClickHouse index TTL is 30 days and Postgres
  retention prunes events/errors, but replay blobs in the blob store do not yet
  have an automatic age-based sweeper. Distinct-ID deletion removes them.
- Remote metrics mode refuses TSDB series deletion clearly in the deletion
  status (`failed`, "remote; series deletion is not supported"); it does not
  delete series in VictoriaMetrics/Mimir.
- Optional v2.3 flags, ClickHouse cluster mode, split-role load proof, TSDB
  snapshot backup/restore, real 30-day deployment and independent security
  review remain open owner gates.
- Known CI exception: `Mira` review service fails on every PR with "could not
  complete for any part of the diff".

## Local tooling note

- Shared heavy commands run through `heavy <minutes> <command>`; build output
  lives under `~/.cache/crowsnest-work/`.
- Disposable `cn-test-pg` and `cn-test-ch` were started for verification and
  must be stopped again when no longer needed.
