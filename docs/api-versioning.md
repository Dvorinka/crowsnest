# API versions and compatibility

The HTTP contract lives in [OpenAPI](../api/openapi.yaml). Every running
instance serves its copy at `/openapi.yaml`. The dashboard client is generated
from the same contract. An integration can use the document served by its
instance to discover which operations that installation supports.

## Stability promise

The API is in preview before Crowsnest 1.0. Starting with 1.0, the documented
`/api/v1` contract stays backward compatible within that API major version:

- Existing HTTP methods, paths, operation IDs, authentication requirements,
  resource identifiers, and documented response status and error codes are
  preserved.
- Response fields retain their names, types, nullability and meaning. Closed
  enumerations retain their documented values. Clients should ignore additional
  response fields.
- Updates can add endpoints, response fields, or optional request fields.
  They can fix behavior that contradicts the documented contract. A
  security fix may also require immediately restricting unsafe behavior.
- Removing an operation, requiring a new input, or changing the meaning of
  a documented field requires a new API major version. A superseding API
  runs alongside the previous major until a published migration window ends.

When deprecating an operation, mark it `deprecated` in OpenAPI and document
its replacement, any known differences, and the planned removal version or
date. Keep the existing behavior during the deprecation window.

## Release and upgrade policy

Application releases and API majors are separate. A new application release
can continue serving `/api/v1`. The OpenAPI `info.version` identifies the
contract revision. A patch corrects the contract without adding capabilities,
a minor revision adds compatible capabilities, and a major revision accompanies
an incompatible API major.

Review changes to the OpenAPI contract alongside their handlers and tests.
Document the selector, scope and module-related errors on affected
operations. See [tenancy](platform/tenancy.md#api) for the current header,
API-key and resource resolution rules. CI checks that registered API routes match the contract and that regeneration
leaves the dashboard client unchanged. For compatible changes, keep exercising
existing request forms as well as the new ones.

An OpenAPI operation on a candidate branch is not a production support
promise. A phase checkbox, an integrated commit, a locally versioned artifact
and a published tag are distinct. Verify the exact candidate, its upgrade
path and client compatibility before publication. See [handoff](../HANDOFF.md)
for observed branch and release state.

PostgreSQL tables, job payloads, and internal probe messages are implementation
details. Upgrade the server, workers, and probes together, take a
[backup](backup-restore.md) before applying migrations, and use the schema
supported by the deployed release.
