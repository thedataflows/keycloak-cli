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
pass, the listed gaps stay open), *met with one stated rule* (the checks pass,
and one known rule gives a result that looks like a difference).

| ADR | Verdict |
| --- | --- |
| [0001](0001-spec-driven-dynamic-api-access.md) | Met with gaps |
| [0002](0002-idempotent-apply-explicit-delete.md) | Met with one stated rule |
| [0003](0003-idempotent-export-import-round-trip.md) | Met with gaps |
| [0004](0004-full-spec-object-coverage.md) | Met with gaps |
| [0005](0005-deduced-relationships-from-admin-guide.md) | Met with gaps |

## Offline results

Measured on 2026-12-19 with `go test -count=1 ./...` and `go test -list`.
The offline tests use `httptest` servers and a stateful fake Keycloak
(`pkg/manifest/fake_keycloak_test.go`). They send no request to a real server.

- 9 of 9 packages with tests pass. 3 packages have no test files.
- 447 top-level tests: 439 pass, 0 fail, 8 are skipped.
- The 8 skipped tests are the 7 `TestLive_*` tests (`KEYCLOAK_LIVE_BASE_URL` is not set) and 1 Docker integration test.
- 79 tests have the name `TestConformance_*`: 19 in `pkg/kcapi`, 59 in `pkg/manifest`, 1 in `pkg/mcpserver`. All 79 pass.

## Live results

Command: `go test -count=1 -run TestLive_ -v -timeout 60m ./pkg/manifest/`.
Realms: `master`, `sync-source`, `sync-source-2`, `sync-target`. The realm
`demo` was skipped on purpose: one fetch of it needs about 24,000 requests.
The tests wrote only in throwaway realms `kcapi-conformance-<unix timestamp>`
and sent a maximum of 8 requests per second. All 7 tests passed in one run of
2018 s on 2026-12-19. The log is `tmp/live-final.log`. No throwaway realm
stays on the server.

| Test | ADR | Result | Time | Measured |
| --- | --- | --- | --- | --- |
| `TestLive_ExportMatchesItsRealm` | 0003 | PASS | 1528 s | 12,223 GET requests, 0 write requests. Each export matches its realm in `compare`. The second export is equal to the first. The dry run has 0 failed results and 0 write requests. |
| `TestLive_ApplyTwiceAndRoundTrip` | 0002, 0003 | PASS | 184 s | Apply of the export to its realm: 257 unchanged, 0 write requests, 0 warnings. The export after the apply is equal to the export before. The second apply of the generated manifest sent 4 PUT requests for write-only values (see [Known rule, not a defect](#known-rule-not-a-defect)). |
| `TestLive_ExportAppliesToEmptyRealm` | 0003 | PASS | 162 s | First apply: 0 failed. Second apply: 257 unchanged, 0 write requests. `compare` matches. |
| `TestLive_OmittedObjectStaysAndDeleteIsExplicit` | 0002 | PASS | 26 s | The apply sent 0 DELETE requests. After the delete run, 14 of 14 objects are gone. |
| `TestLive_EveryCollectionTypeIsFetchable` | 0004 | PASS | 46 s | 69 of 69 types. Logged, not failed: 3 types are not listable (`authenticatorconfig`, `authenticatorconfiginfo`, `certificate`), and the server gave status 400, 403, 404 or 501 for some collections. |
| `TestLive_EveryRealmGetOperationInvokes` | 0001 | PASS | not recorded | 40 of 40 operations. The test accepts the statuses 501 and 404 of the server. |
| `TestLive_RelationshipKindsMatchDirectReads` | 0005 | PASS | not recorded | 18 relationship kinds, 151 relationships. Each kind has the same count as the direct reads. |

Size of each export in `TestLive_ExportMatchesItsRealm`:

| Realm | Resources | Relationships |
| --- | --- | --- |
| `master` | 120 | 113 |
| `sync-source` | 152 | 151 |
| `sync-source-2` | 147 | 149 |
| `sync-target` | 317 | 314 |

### Fixes found by the live runs

Earlier live runs on 2026-12-19 failed in `TestLive_ApplyTwiceAndRoundTrip` and
`TestLive_ExportAppliesToEmptyRealm`. These fixes are in the code, and the
final live run above passed with them:

1. Field rules with the role `unordered`. A field that Keycloak keeps as a set is compared in any order, at each depth. `protocolMappers` of `client` and `clientscope`, and `config` of `component`, are `unordered`.
2. A value that only the server has is not a difference when it is `false`, `0`, `""`, `"false"` or `"0"`.
3. The payload of `client-role-composite` keeps the client of the role. 27 warnings are gone.
4. The export sorts the string lists of `unordered` fields.

### Known rule, not a defect

A manifest that holds write-only values (`credentials`, `config.clientSecret`)
gives `updated` on each apply. The server does not return these values, so
the apply cannot compare them. The live test logged 4 PUT requests for this
rule in the second apply of the generated manifest.

## ADR 0001: dynamic API access

Verdict: met with gaps.

Measured: the live server answered 40 of 40 GET operations that have only the
realm in the path, addressed by the exact spec path (`Call.Path`). The offline
conformance tests of `pkg/kcapi` pass.

Gaps:

1. Only one real spec version was tested: the 26.7.4 spec, on a 26.7.1 server.
2. `kong-yaml` is still in `go.mod` and in `vendor/`.

## ADR 0002: idempotent apply, explicit delete

Verdict: met with one stated rule.

Measured: an object that is not in the manifest stays (0 DELETE requests in an
apply). A delete run removes 14 of 14 objects. The second apply creates
nothing and has no failure. The apply of an export to its realm gives 257
unchanged results and 0 write requests.

Stated rule: a manifest with write-only values gives `updated` on each apply
(see [Known rule, not a defect](#known-rule-not-a-defect)).

Gaps:

1. The rule for a value that only the server has is broad: `false`, `0`, `""`, `"false"` and `"0"` are all no difference. The rule can hide a nested server default that is not a zero value in its meaning.

## ADR 0003: export and import round trip

Verdict: met with gaps.

Measured: on 4 live realms, the export matches its realm and a second export
is equal. The apply of an export to its own realm sent 0 write requests. The
apply of a renamed export to a server without the realm had 0 failures, the
second apply sent 0 write requests, and `compare` matches.

Gaps:

1. The canonical export sorts lists of objects by name. A list whose order has a meaning and that is not `unordered` gives `updated` when the export is applied.
2. No round-trip test exists for each object type and for mixed subsets of types.
3. An import on a different server relies on names. References in nested objects keep the ids of the source server.
4. The realm `demo` and export files in YAML were not tested live.

## ADR 0004: full object coverage

Verdict: met with gaps.

Measured: 69 of 69 types with a collection GET were fetched from the live
server with no failure. 3 types are not listable (`authenticatorconfig`,
`authenticatorconfiginfo`, `certificate`).

Gaps:

1. The server gave status 400, 403, 404 or 501 for some collections. These collections were not read.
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

- The realm `demo` was not read.
- Export files in YAML were not tested live.
- Only one real spec version and one server version were used.
