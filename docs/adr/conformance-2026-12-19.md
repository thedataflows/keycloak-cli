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
| [0002](0002-idempotent-apply-explicit-delete.md) | Met with gaps |
| [0003](0003-idempotent-export-import-round-trip.md) | Met with gaps |
| [0004](0004-full-spec-object-coverage.md) | Met with gaps |
| [0005](0005-deduced-relationships-from-admin-guide.md) | Met with gaps |

This table gives the verdicts after the [Contained test runs, 2026-12-20](#contained-test-runs-2026-12-20)
section. That section has the first live run of the 2026-12-20 code.
The earlier state is in the [Gap closure](#gap-closure) work. The
sections before `Gap closure` describe the code of the first live run, and
their numbers are not the current numbers.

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

## Gap closure

This section was added on 2026-12-19, after commit `b132032` and uncommitted
work on it closed gaps of the sections above. It is in this file, and not in a
new report, because the date is the same.

### Offline results after the gap closure

Measured on 2026-12-19 with `go test -count=1 ./...` and `go test -list`,
and measured again after the last review fixes with the same numbers.

- 9 of 9 packages with tests pass. 3 packages have no test files.
- 486 top-level tests: 478 pass, 0 fail, 8 are skipped.
- The 8 skipped tests are the 8 `TestLive_*` tests (`KEYCLOAK_LIVE_BASE_URL` is not set). The Docker integration test is deleted.
- 95 tests have the name `TestConformance_*`: 24 in `pkg/kcapi`, 70 in `pkg/manifest`, 1 in `pkg/mcpserver`. All 95 pass.
- `go test -race -p 1 -parallel 2 -timeout 30m ./pkg/manifest/` needed about 440 s, with a memory peak of 1.47 GB. `go test ./pkg/manifest/` had a memory peak of 445 MB in 27 s. These numbers are from the lead of the work, not from this measurement. The section [Remaining items, 2026-12-20](#remaining-items-2026-12-20) has the newer numbers.

### Memory leak found and fixed

The process-wide caches of the `libopenapi` library kept each parsed spec:
about 10 MB for each `kcapi.NewSpec`. 10 loads kept 104 MB. `NewSpecFromBytes`
now clears these caches after each load, and 10 loads keep 19 MB. The test
`TestNewSpec_DoesNotKeepEarlierDocuments` proves this. The tests of
`pkg/manifest` and `pkg/kcapi` also set a hard memory limit for the test
process (`testutil.LimitMemory`: `RLIMIT_AS` 10 GiB on Linux, Go memory limit
8 GiB).

### Live results after the gap closure

One run at 21:11 on 2026-12-19, Keycloak 26.7.1, 1143 s, 8 of 8 tests PASS.

| Test | ADR | Result | Time | Measured |
| --- | --- | --- | --- | --- |
| `TestLive_ExportMatchesItsRealm` | 0003 | PASS | 705 s | 5,629 GET requests, 0 write requests. |
| `TestLive_ApplyTwiceAndRoundTrip` | 0002, 0003 | PASS | 193 s | Second apply: 20 unchanged, 4 updated (write-only values). Apply of the export: 257 unchanged, 0 write requests. Negative control: after a change, `compare` gives no match and the apply gives 1 updated. |
| `TestLive_ExportAppliesToEmptyRealm` | 0003 | PASS | 131 s | Second apply: 257 unchanged, 0 write requests. |
| `TestLive_OmittedObjectStaysAndDeleteIsExplicit` | 0002 | PASS | 26 s | |
| `TestLive_PartialNestedMapConverges` | 0002 | PASS | 1 s | Apply 2 and apply 3: unchanged, 0 write requests. |
| `TestLive_EveryCollectionTypeIsFetchable` | 0004 | PASS | not recorded | 52 of 69 types read. 17 types are absent on the server (status 403, 404 or 501). 3 types are not listable. The spec has 76 types. |
| `TestLive_EveryRealmGetOperationInvokes` | 0001 | PASS | not recorded | 40 of 40 operations. |
| `TestLive_RelationshipKindsMatchDirectReads` | 0005 | PASS | not recorded | 13 relationship kinds, 121 relationships. |

Size and cost of each export in `TestLive_ExportMatchesItsRealm`:

| Realm | Resources | Relationships | GET requests |
| --- | --- | --- | --- |
| `master` | 120 | 113 | 309 |
| `sync-source` | 152 | 149 | 285 |
| `sync-source-2` | 147 | 147 | 283 |
| `sync-target` | 317 | 312 | 955 |

The test for the 4 realms went from 12,223 GET requests to 5,629 GET requests.
The relationship counts are lower than in the first run, because a fetch now
returns only the relationships of the fetched objects.

### Live run after the last review fixes

Third live run on 2026-12-19, Keycloak 26.7.1, one process, 1143 s, 8 of 8
tests PASS. The log is `tmp/live-final3.log`. All result counts and request
numbers are the same as in the 21:11 run.

| Test | Result | Time | Measured |
| --- | --- | --- | --- |
| `TestLive_ExportMatchesItsRealm` | PASS | 705 s | 5,629 GET requests, 0 write requests. |
| `TestLive_ApplyTwiceAndRoundTrip` | PASS | 193 s | Second apply: 20 unchanged, 4 updated. |
| `TestLive_ExportAppliesToEmptyRealm` | PASS | 131 s | Second apply: 257 unchanged, 0 write requests. |
| `TestLive_OmittedObjectStaysAndDeleteIsExplicit` | PASS | 26 s | |
| `TestLive_PartialNestedMapConverges` | PASS | 1 s | |
| `TestLive_EveryCollectionTypeIsFetchable` | PASS | not recorded | 52 of 69 types read. |
| `TestLive_EveryRealmGetOperationInvokes` | PASS | not recorded | 40 of 40 operations. |
| `TestLive_RelationshipKindsMatchDirectReads` | PASS | not recorded | 13 relationship kinds, 121 relationships. |

The rule for a zero value that only the server has logged one key in this run:
the key `verified` of `domains` of an organization.

### State of each gap

| ADR | Gap of the sections above | State | Evidence |
| --- | --- | --- | --- |
| 0001 | Only one real spec version was tested | Open | The repository has no second spec file for the offline tests. |
| 0001 | `kong-yaml` is in `go.mod` and `vendor/` | Closed | `go.mod` and `vendor/` do not have it. |
| 0002 | The rule for a value that only the server has is broad | Open | The rule stays. The live log shows that it is used only for the key `verified` of `domains` of an organization. |
| 0002 | Write-only values give `updated` on each apply | Partly | The result is `updated` with a warning that names the fields (`TestConformance_WriteOnlyValueGivesWarning`). The update is still sent. |
| 0003 | The canonical export sorts lists of objects by name | Closed | The export keeps the list order and sorts only `unordered` fields (`TestConformance_CanonicalExportKeepsListOrder`). |
| 0003 | No round-trip test for each object type and for mixed subsets | Partly | `TestConformance_RoundTripEachType` proves 14 of 76 types on the fake server. `TestConformance_RoundTripSubsets` proves 66 subsets (11 types and 55 pairs). |
| 0003 | References in nested objects keep the ids of the source server | Closed for the fields with a `reference` rule | The export writes the name, also for an object outside the export (`TestConformance_ReferenceFieldsAreExportedByName`, `TestConformance_SubsetExportHasNoForeignID`). A reference with no rule keeps the id. |
| 0003 | The realm `demo` and YAML export files were not tested live | Open | No live run. |
| 0004 | Some collections were not read (server status) | Open | 17 of 69 types are absent on the test server. Types with no list operation are reported (3). |
| 0004 | Keycloak type names are hard-coded outside the registry | Partly | The vocabulary test is a ratchet. 10 literals stay: 6 in `pkg/kcapi/contracts.go` (`priorityRules`), 1 in `knowledge.go`, 1 in `runtime.go`, 1 in `pkg/manifest/manifest.go`, 1 in `pkg/mcpserver/server.go`. |
| 0004 | Action endpoints are reachable through `invoke` only | Closed as a stated rule | 35 action paths with no schema and no GET are not resource types. A manifest cannot name them. |
| 0005 | Keycloak type names are hard-coded outside the registry | Partly | Same as the row of ADR 0004. |
| 0005 | The registry and the field overrides are process-wide | Partly | Each `Spec` that is loaded from a path keeps its own tables (`TestService_KeepsItsOwnRegistry`). The functions with no service (`NormalizeForApply`, `NormalizeRoundTrip`, `CompareRoundTrip`, `LoadPaths`, `Resource.Identifier`, `Resource.Name`) use the spec of the last load. A `Spec` from bytes or from a URL has no override directory. |
| 0005 | A pair relationship read needs N x M requests | Closed | A parent of a different type is read from the mappings listing (`TestConformance_DifferentTypeParentsAreReadFromTheMappingsListing`). The live export went from 12,223 to 5,629 GET requests. |

Types that `TestConformance_RoundTripEachType` does not prove: 54 types have no
create operation or no list operation, and 8 types cannot be seeded on the fake
server (`authenticationexecution`, `authenticatorconfig`, `certificate`,
`credential`, `globalrequestresult`, `localization`, `policy`,
`resourceserver`).

### New open gaps

1. A manifest value that is a zero value and that the server does not store gives `updated` on each apply. The rule that made the two sides equal was removed after a review, because it hid values that the user set.
2. A new live run deletes an old throwaway realm only when it is older than 2 hours.

### Verdicts after the gap closure

| ADR | Verdict | Open or partly closed |
| --- | --- | --- |
| [0001](0001-spec-driven-dynamic-api-access.md) | Met with gaps | One spec version tested. |
| [0002](0002-idempotent-apply-explicit-delete.md) | Met with gaps | Server-only zero rule is broad. A manifest zero value that the server does not store gives `updated`. Write-only values give `updated` with a warning. |
| [0003](0003-idempotent-export-import-round-trip.md) | Met with gaps | Round trip proved for 14 of 76 types and 66 subsets. Realm `demo` and YAML export files not tested live. |
| [0004](0004-full-spec-object-coverage.md) | Met with gaps | 10 vocabulary literals outside the registry. 17 types absent on the test server. |
| [0005](0005-deduced-relationships-from-admin-guide.md) | Met with gaps | 10 vocabulary literals outside the registry. Functions with no service use the spec of the last load. |

## Remaining items, 2026-12-20

This section was added on 2026-12-20. It records the work on the open and
partly closed gaps of the `Gap closure` section.

When this section was written, no live run was made on this code. The section
[Contained test runs, 2026-12-20](#contained-test-runs-2026-12-20) has the
first live run of this code. The offline test counts were not measured again for this section.

| Item | State | Evidence |
| --- | --- | --- |
| Keycloak vocabulary outside the registry | Closed | The vocabulary baseline is empty: 0 literals. The path preferences moved to the registry (`pathPreferences`). `TestConformance_OperationSelectionSnapshot` holds the selected operation of each type in a snapshot of 852 lines (golden file `operation_selection.26.7.4.golden`). |
| Functions that use the spec of the last load | Closed | No function uses the spec of the last load. `kcapi.DefaultSpec` and `kcapi.DefaultRegistry` are deleted. Tests: `TestTwoServices_ExportAndCompareUseTheirOwnRegistry`, `TestSpecFromBytes_HasItsOwnDefaultTables`. |
| The broad rule for a zero value that only the server has | Closed, with a new risk | The rule is deleted. Only registry rules excuse a key that only the server has: `merged` and `server-default`. |
| Round trip for each object type | Closed as a strict test | `TestConformance_RoundTripEachType` is strict: 76 types, 14 pass, 62 have a reason that the test computes from the spec, 0 are in neither group. The golden file `roundtrip-types-26.7.4.txt` lists the 14 types. |
| A manifest zero value that the server does not store | Open, by design | No stateless fix exists. The result is `updated` with a warning that names the field. |
| Second spec version | Open | Not done. The machine has no other spec file. |
| Concurrent spec loads | Closed | The loads are guarded (`TestNewSpec_ConcurrentLoadsAndReadsAreSafe`). |
| Realm `demo` and YAML export files tested live | Open | The live tests `TestLive_FetchCostOfLargeRealm` and `TestLive_YAMLExportRoundTrip` are written. When this section was written, they did not run. See [Contained test runs, 2026-12-20](#contained-test-runs-2026-12-20). |

Open risk of the deleted zero rule: a hand-written manifest that omits a nested
key that the server adds with `false` or `0` can get a PUT request on each
apply. `TestConformance_PartialProtocolMapperOfAClientScope` pins this risk on
the fake server: a protocol mapper with no `consentRequired` key, against a
server that has `consentRequired: false`, gives `updated` and one PUT request
on each run. When this section was written, no rule was added for it. The
section [Contained test runs, 2026-12-20](#contained-test-runs-2026-12-20)
records the live measurement and the rules.

Memory of the tests (numbers from the lead of the work, not from this
measurement): the tests set the Go memory limit to 1500 MiB, and a watchdog
reads the resident memory each 100 ms and stops the test process when it is
more than 2 GiB (`testutil.LimitMemory`). All 6 packages that load the spec
call it. `go test ./pkg/manifest/` has a peak of 189 MB in
16 s. `go test -race -p 1 -parallel 2 -timeout 30m ./pkg/manifest/` has a peak
of 678 MB in 259 s.

### Verdicts on 2026-12-20

| ADR | Verdict | What changed | Open |
| --- | --- | --- | --- |
| [0001](0001-spec-driven-dynamic-api-access.md) | Met with gaps | No change. | One spec version tested. |
| [0002](0002-idempotent-apply-explicit-delete.md) | Met with gaps (live run: see the next section) | The comparison of an apply changed: the broad zero rule is deleted. | The risk of a PUT on each apply for an omitted nested key. A manifest zero value that the server does not store gives `updated` with a warning. Write-only values give `updated` with a warning. |
| [0003](0003-idempotent-export-import-round-trip.md) | Met with gaps (live run: see the next section) | The same comparison change. The round trip test for each type is strict. | Realm `demo` and YAML export files not tested live. |
| [0004](0004-full-spec-object-coverage.md) | Met with gaps | The vocabulary gap is closed offline. | 17 types absent on the test server. |
| [0005](0005-deduced-relationships-from-admin-guide.md) | Met with gaps | The vocabulary gap and the last-load gap are closed offline. | No live run on this code. |

## Contained test runs, 2026-12-20

All runs of this section used the task `mise run ci:test`. The tests ran in a
Dagger engine container that Podman starts with a kernel memory limit. The
numbers are from the lead of the work, not from a measurement for this report.

### Proof of the memory limit

- Limit check: Podman reports 4,294,967,296 bytes for memory and for memory with swap. The cgroup file of the kernel has the same value.
- Negative proof with `CI_MEMORY=1g`: an allocation of 2 GB in the test container was stopped by the kernel. The exit code was 137, and 1 process was stopped at the limit. The available memory of the host was 53,870 MB before and 53,774 MB after.

### Unit run

9 of 9 packages pass. The peak memory of the engine was 3.9 GB of 4 GiB. 0
processes were stopped at the limit.

### Live run in the container

This is the first live run of the 2026-12-20 code. Server: a new Keycloak
26.7.1 with an empty database, realm `master`. Time: 563 s. Result: 10 tests
pass, 1 is skipped. The peak memory of the engine was 1.44 GB. The peak of the
test process was about 216 MB.

| Test | Result | Time |
| --- | --- | --- |
| `TestLive_ExportMatchesItsRealm` | PASS | 71 s |
| `TestLive_ApplyTwiceAndRoundTrip` | PASS | 190 s |
| `TestLive_ExportAppliesToEmptyRealm` | PASS | 128 s |
| `TestLive_OmittedObjectStaysAndDeleteIsExplicit` | PASS | 26 s |
| `TestLive_PartialNestedMapConverges` | PASS | 1 s |
| `TestLive_PartialManifestConverges` | PASS | 8 s |
| `TestLive_YAMLExportRoundTrip` | PASS | 65 s |
| `TestLive_EveryCollectionTypeIsFetchable` | PASS | 34 s |
| `TestLive_EveryRealmGetOperationInvokes` | PASS | 5 s |
| `TestLive_RelationshipKindsMatchDirectReads` | PASS | 36 s |
| `TestLive_FetchCostOfLargeRealm` | Skipped | not run |

`TestLive_FetchCostOfLargeRealm` needs `KEYCLOAK_LIVE_COST_REALM`. It was not set.

### The risk of a hand-written partial manifest

The risk is now measured, and closed for the measured keys.
`TestLive_PartialManifestConverges` was red: a client scope and a client were
updated on each run. The causes were `consentRequired: false`, which the
server adds to each protocol mapper, and client attributes that the server
adds. The test is green after three registry rules:

1. `server-default` for the key `consentRequired` in `protocolMappers` of a client.
2. `server-default` for the key `consentRequired` in `protocolMappers` of a client scope.
3. `merged` for `attributes` of a client.

Embedded ids were already ignored.

### Verdicts after the contained runs

| ADR | Verdict | Evidence | Open |
| --- | --- | --- | --- |
| [0001](0001-spec-driven-dynamic-api-access.md) | Met with gaps | `TestLive_EveryRealmGetOperationInvokes` passes on this code. | One spec version tested. |
| [0002](0002-idempotent-apply-explicit-delete.md) | Met with gaps | `TestLive_ApplyTwiceAndRoundTrip`, `TestLive_OmittedObjectStaysAndDeleteIsExplicit`, `TestLive_PartialNestedMapConverges` and `TestLive_PartialManifestConverges` pass on this code. | Items 3, 4 and 5 of the list below. |
| [0003](0003-idempotent-export-import-round-trip.md) | Met with gaps | `TestLive_ExportMatchesItsRealm`, `TestLive_ExportAppliesToEmptyRealm` and `TestLive_YAMLExportRoundTrip` pass on this code. The gap of YAML export files is closed. | Only the realm `master` of a new server was used. |
| [0004](0004-full-spec-object-coverage.md) | Met with gaps | `TestLive_EveryCollectionTypeIsFetchable` passes on this code. | Second spec version. |
| [0005](0005-deduced-relationships-from-admin-guide.md) | Met with gaps | `TestLive_RelationshipKindsMatchDirectReads` passes on this code. | Second spec version. |

### Still open

1. The realm `demo` and the old `sync-*` realms were not used in the container run. The run used only the realm `master` of a new server.
2. A second spec version was not tested.
3. A manifest zero value that the server does not store gives `updated` with a warning.
4. Write-only values give `updated` with a warning.
5. Other server defaults in nested objects, which no test measured, can still give a PUT request on each apply.

## Not checked

- The realm `demo` and the old `sync-*` realms were not read on the 2026-12-20 code.
- Only one real spec version and one server version were used.
