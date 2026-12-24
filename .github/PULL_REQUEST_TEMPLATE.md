## Summary

<!-- What does this PR do, and why? Link issues: closes #123 -->

## Verification

<!-- Check what you actually ran on this revision. Do not count skipped tests as passing. -->

- [ ] `just check` passes on PostgreSQL 16 (gofmt, vet, build, tests with `-race`, migrations up/down/up)
- [ ] `just web-check` passes (if `api/openapi.yaml`, generated types, mocks, or `web/` changed)
- [ ] `just sentry-contract` passes (if error ingest, grouping, source maps, or check-ins changed)
- [ ] `helm lint charts/crowsnest --strict` passes (if `charts/` changed)
- [ ] Smoke-tested the affected path end to end (describe command, revision, and result below)

## Contract, migrations, and original code

- [ ] API changes start in `api/openapi.yaml` and regenerate `web/src/api/schema.d.ts` via `just web-generate`
- [ ] Existing landed migrations are untouched; new schema changes use `just migration <name>`
- [ ] New code and assets are original crowsnest work; any legacy rewrite files and `NOTICE` are updated together
- [ ] Dependencies use permissive licenses and lockfiles are updated

## Notes for reviewers

<!-- Trade-offs, residual risks, open owner gates, and docs updated. -->
