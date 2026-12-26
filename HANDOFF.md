# crowsnest handoff

Updated: 2026-12-25. The [roadmap](ROADMAP.md) owns scope and acceptance and
the [execution guide](docs/completion-plan.md) owns slices A1 to A4.

## Current checkout and PR

- Branch: `feat/roadmap-v1.5-onward` in this worktree, PR
  [#3](https://github.com/Dvorinka/crowsnest/pull/3) against `main`.
- Base merge: `origin/main` merged at `1504cb8` with a merge commit. Main's
  clean-room versions of shared agent/importer/CSS/docs files were kept,
  `preview/` was removed, and the branch agent log-tail frame was re-applied.
- Additional fixes after review: `93f5fbf` linear OTLP ID scan with benchmark
  and equivalence fuzz, ETag panic/no-store/streaming/HEAD/download fixes,
  atomic generation-published artifact bundles and replay blob retention
  sweeper; `496d2eb` Overview hook order fix and non-negative entity chart
  axes.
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
- Browser QA: 16 screenshots at 1440x900 and 390x844 light/dark for Overview
  Watch, Entity timeline, Settings Privacy and Replay player; zero console
  errors, zero overflow, visually reviewed (`~/.cache/crowsnest-work/shots/`).
- Seeded first-load API medians (sum of first-load endpoints): Overview
  416.6 ms / 79.2 KB, Inbox 70.8 ms / 13.2 KB, Hosts 67.9 ms / 30.6 KB;
  conditional repeats return 304 with zero bytes.
- Log ingest p95: 105.2 and 108.5 ms in two 5 s runs (baseline 137.9 ms, 23%
  lower), p50 50 to 52 ms, 1,540 to 1,600 logs/s. Decode benchmark is 0.276 ms
  per 25-log batch, so fsync/group commit is the limiting factor; 50% target
  not reached.

## Known remaining gaps

- Log ingest p95 improved from 137.9 ms to 105.2-108.5 ms, not the 50% target;
  the spool fsync/group-commit path dominates request latency (decode is under
  1%).
- Session replay blobs now have a bounded age-based sweeper that follows the
  sessions retention setting (fallback to global retention), including local
  and S3 stores; stores without modification times are left untouched.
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
