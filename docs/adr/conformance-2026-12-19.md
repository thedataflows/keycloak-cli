---
type: Reference
title: ADR conformance report 2026-12-19
description: Measured conformance of the work tree on commit e2fb4f1 with ADR 0001 to 0005, with the open gaps.
tags: [adr, conformance, report]
timestamp: 2026-12-19T00:00:00Z
---

# ADR conformance report 2026-12-19

Checked code: the work tree with uncommitted changes on commit `e2fb4f1`.
Spec: `keycloak-oapi/26.7.4.spec.json`. Live server: Keycloak 26.7.1.
This report replaces the [report of 2026-12-18](conformance-2026-12-18.md).
The checks are tests in the repository: `TestConformance_*` (offline) and
`TestLive_*` (live server).

Verdicts: *met* (offline and live checks pass), *met with gaps* (the checks
pass, the listed gaps stay open), *not confirmed* (a live check failed, and
the fix has no live run).

| ADR | Verdict |
| --- | --- |
| [0001](0001-spec-driven-dynamic-api-access.md) | Met with gaps |
| [0002](0002-idempotent-apply-explicit-delete.md) | Not confirmed |
| [0003](0003-idempotent-export-import-round-trip.md) | Not confirmed |
| [0004](0004-full-spec-object-coverage.md) | Met with gaps |
| [0005](0005-deduced-relationships-from-admin-guide.md) | Met with gaps |

## Offline results

Measured on 2026-12-19 with `go test -count=1 ./...` and `go test -list`.
The offline tests use `httptest` servers and a stateful fake Keycloak
(`pkg/manifest/fake_keycloak_test.go`). They send no request to a real server.

- 9 of 9 packages with tests pass. 3 packages have no test files.
- 443 top-level tests: 435 pass, 0 fail, 8 are skipped.
- The 8 skipped tests are the 7 `TestLive_*` tests (`KEYCLOAK_LIVE_BASE_URL` is not set) and 1 Docker integration test.
- 75 tests have the name `TestConformance_*`: 19 in `pkg/kcapi`, 55 in `pkg/manifest`, 1 in `pkg/mcpserver`. All 75 pass.

## Live results

Command: `go test -count=1 -run TestLive_ -v -timeout 60m ./pkg/manifest/`.
Realms: `master`, `sync-source`, `sync-source-2`, `sync-target`. The realm
`demo` was skipped on purpose: one fetch of it needs about 24,000 requests.
The tests wrote only in throwaway realms `kcapi-conformance-<unix timestamp>`
and sent a maximum of 8 requests per second. Each row is the last successful
run of the test on 2026-12-19.

| Test | ADR | Result | Measured |
| --- | --- | --- | --- |
| `TestLive_ExportMatchesItsRealm` | 0003 | PASS | 12,223 GET requests, 0 write requests. Each export matches its realm in `compare`. The second export is equal to the first. The dry run has 0 failed results. |
| `TestLive_ApplyTwiceAndRoundTrip` | 0002, 0003 | FAIL | Second apply: 0 created, 0 failed, 5 updated (3 users, 1 organization, 1 identity provider). The apply of the export sent 6 write requests. The test expects 0. |
| `TestLive_ExportAppliesToEmptyRealm` | 0003 | FAIL | The client `realm-management` got status 403. The second apply sent 18 write requests. The test expects 0. |
| `TestLive_OmittedObjectStaysAndDeleteIsExplicit` | 0002 | PASS | The apply sent 0 DELETE requests. After the delete run, 14 of 14 objects are gone. |
| `TestLive_EveryCollectionTypeIsFetchable` | 0004 | Not completed | 68 of 72 types before the last code change. Of the 4 others, 3 are not listable and 1 got status 400. There is no completed run after the last change. |
| `TestLive_EveryRealmGetOperationInvokes` | 0001 | PASS | 40 of 40 operations. The server gave status 501 for `client-types` and `users-management-permissions`, and status 404 for `organizations` and `organizations/count`. The test accepts these statuses. |
| `TestLive_RelationshipKindsMatchDirectReads` | 0005 | PASS | 18 relationship kinds, 151 relationships, 527 GET requests. Each kind has the same count as the direct reads. |

Size of each export in `TestLive_ExportMatchesItsRealm`:

| Realm | Resources | Relationships |
| --- | --- | --- |
| `master` | 120 | 113 |
| `sync-source` | 152 | 151 |
| `sync-source-2` | 147 | 149 |
| `sync-target` | 317 | 314 |

### Fixes after the live runs

Two fixes were made for the two failed tests, after the runs above:

1. Field rules with the role `unordered`. A list field that Keycloak keeps as a set is compared in any order, so a different order is not an update.
2. A zero value (`false`, `0`, `""`) that only the server has in a nested object is not a difference.

The two fixes pass on the offline fake server only. The live server went down
before a new live run. **The fixes are not confirmed on a live server.** The
two FAIL rows stay until a live run passes.

### Known rule, not a defect

A manifest that holds write-only values (`credentials`, `config.clientSecret`)
gives an update on each apply. The server does not return these values, so
the apply cannot compare them.

## ADR 0001: dynamic API access

Verdict: met with gaps.

Measured: the live server answered 40 of 40 GET operations that have only the
realm in the path, addressed by the exact spec path (`Call.Path`). The offline
conformance tests of `pkg/kcapi` pass.

Gaps:

1. Only one real spec version was tested: the 26.7.4 spec, on a 26.7.1 server.
2. `kong-yaml` is still in `go.mod` and in `vendor/`.

## ADR 0002: idempotent apply, explicit delete

Verdict: not confirmed.

Measured: an object that is not in the manifest stays (0 DELETE requests in an
apply). A delete run removes 14 of 14 objects. The second apply creates
nothing and has no failure, but it updated 5 objects on the live server.

Gaps:

1. The fix for the 5 updates has no live run (see [Fixes after the live runs](#fixes-after-the-live-runs)).

## ADR 0003: export and import round trip

Verdict: not confirmed.

Measured: on 4 live realms, the export matches its realm and a second export
is equal. The apply of an export to its own realm sent 6 write requests. The
apply of a renamed export to a server without the realm had a 403 failure,
and the second apply sent 18 write requests.

Gaps:

1. The fixes for the two failed tests have no live run.
2. No round-trip test exists for each object type and for mixed subsets of types.
3. An import on a different server relies on names. References in nested objects keep the ids of the source server.

## ADR 0004: full object coverage

Verdict: met with gaps.

Measured: 68 of 72 types with a collection GET were fetched from the live
server with no failure, before the last code change.

Gaps:

1. `TestLive_EveryCollectionTypeIsFetchable` has no completed run on the current code.
2. Keycloak type names are still hard-coded outside the registry, in `pkg/manifest` and `pkg/kcapi`.
3. Action endpoints are reachable through `invoke` only. The manifest layer does not use them.

## ADR 0005: deduced relationships

Verdict: met with gaps.

Measured: on the live realm `sync-source`, 18 relationship kinds with 151
relationships have the same counts as direct reads of the relationship paths.

Gaps:

1. Keycloak type names are still hard-coded outside the registry, in `pkg/manifest` and `pkg/kcapi`.
2. The registry and the field overrides are process-wide.
3. A read of a pair relationship between two different types needs N x M requests.

## Not checked

- The two fixes after the live runs were not run on a live server.
- The realm `demo` was not read.
- Only one real spec version and one server version were used.
