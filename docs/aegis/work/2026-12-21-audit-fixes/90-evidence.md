---
type: Index
title: Audit checks for issues 0041 through 0089
description: Final gate results, test coverage and performance measurements for the 49 audit issues.
tags: [audit, issues, evidence]
timestamp: 2026-12-21T00:00:00Z
---

# Audit checks for issues 0041 through 0089

All five [gates](10-intent.md#gates) passed. See the [issue ledger](../../../issues/index.md) for current status and the [checkpoint](20-checkpoint.md) for the change history. Logs are local, private and ignored by Git.

## Final results

The audit used source `1687f8f` and issue baseline `1595d20`. After `ac60020`, `f1ff0eb` recorded the manifest and comparison fixes, publication (0054) and `WithSpec` (0078). `1720da7` recorded the MCP fixes. Independent verification and `ponytail-review` included the final 0077 fix.

The lead compared all 303 monitored inputs before and after the five runs and after the source commits. They were byte-for-byte identical. The lead checked the SHA-256 of `ci/main.go` on disk: `d287986cce8545316aba1889eeabddf5b360f564aa240fe704cee3cea7bd4444`. The runner did not print this hash.

The lead ran the gates in the order below with `CI_MEMORY=1984m`. Lines 1–2 of each log show the shared limit (`memory.max=2080374784` bytes), swap off and a verified Dagger engine ID unique to that run. Each gate exited 0 with `oom=0` and `oom_kill=0`. All peaks were below 2 GiB. The race and 26.6.2 live peaks exceeded `memory.max` by 8192 bytes.

| Gate | Passed checks | Shared peak (bytes) | Local log and lines |
| --- | --- | ---: | --- |
| `unit` | Vet, `TestAudit0067LiveResults` with five cases in `ci/`, and 10 root-module packages | 1377882112 | `tmp/audit49-final-unit.log:11–36,76` |
| `adr` | Same 130 top-level tests per bundled spec (26.6.2 and 26.7.4), including `TestADR0068RelationshipOnlyCompare` | 1469386752 | `tmp/audit49-final-adr.log:3,38702–38707,66974,105705–105710,134054` |
| `race` | 95 top-level tests matching `^Test(Audit\|ADR)` in five packages: `auth`, `auth/internal`, `kcapi`, `manifest`, `mcpserver`. No race warning. | 2080382976 | `tmp/audit49-final-race.log:66–41517,41556` |
| `e2e-2662` | 12 top-level tests, Keycloak 26.6.2 with spec 26.6.2 | 2080382976 | `tmp/audit49-final-2662.log:524–4496,4640` |
| `e2e` | Same 12 tests, Keycloak 26.7.1 with spec 26.7.4 | 1802620928 | `tmp/audit49-final-2671.log:544–4634,4786` |

Both live gates used `CI_RUN=^TestLive_`. `TestLive_ServerVersion` confirmed the server and spec versions at lines 4494 and 4632, respectively. The ADR, race and live logs show no skips. The root-module unit output lists packages, not individual tests or skips.

### Live export controls

Each unchanged export replay below had zero failures and zero write requests. In `TestLive_ApplyTwiceAndRoundTrip`, changing one client description produced one update, one write request and no failures. The counts and line numbers refer to the two live logs above.

| Control | 26.6.2 result (line) | 26.7.1 result (line) |
| --- | --- | --- |
| Apply the export to its own realm | 242 unchanged (1237) | 249 unchanged (1277) |
| Change one client description | 241 unchanged, 1 updated (2113) | 248 unchanged, 1 updated (2181) |
| `TestLive_ExportAppliesToEmptyRealm`, second apply of the renamed export | 242 unchanged (2795) | 249 unchanged (2885) |
| `TestLive_YAMLExportRoundTrip` | 242 unchanged (3729) | 249 unchanged (3840) |

## Checks by issue

| Issue | What to check | Test and benchmark functions |
| --- | --- | --- |
| 0041 | A failed item or parent lookup blocks dependent writes. A genuine 404 permits fallback. | `TestAudit0041FailedObjectLookups` |
| 0042 | Replace only declared references in the same realm. Keep literal text and role names. | `TestAudit0042OnlyDeclaredReferences`<br>`TestAudit0042RoleMappingNameCollisions` |
| 0043 | Stop at the first failed write unless `--continue-on-error` is set. Keep access if replacement fails. | `TestAudit0043StopBatchWritesAtFirstFailure` |
| 0044 | Cancellation stops pending writes, reconciliation reads and queued MCP apply calls. | Manifest: `TestAudit0044ReconcileMembershipGetCancellation`<br>Manifest: `TestAudit0044ApplyCancellation`<br>MCP: `TestAudit0044QueuedApplyCancellation` |
| 0045 | A failed membership read blocks writes. Confirm membership after a 409. | `TestAudit0045VerifyMembershipBeforeSuccess`<br>`TestApplyRelationshipConflictHandledAsSuccess` |
| 0046 | Directory exports keep the full selection or reject reuse. Check stale files, permissions and symlinks. | `TestAudit0046ForcedDirectoryExportPreservesFileMode`<br>`TestAudit0046ForcedSmallerExportThroughDirectorySymlink`<br>`TestAudit0046DirectoryExportIsCompleteAndFreeOfStaleManifests` |
| 0047 | Token updates preserve unrelated bytes, line endings and the final newline state. | `TestAudit0047PreserveUnrelatedSettingsWhenSavingTokens` |
| 0048 | Export and replay same-name roles separately for each client and realm. | `TestAudit0048SameNameRolesKeepTheirParents` |
| 0049 | Keep user keys named like write-only fields. Exclude real secrets from exports and comparisons. | `TestAudit0049UserKeysNamedLikeWriteOnlyFieldsSurvive` |
| 0050 | Subset exports resolve parent and field names without adding parents. Report required read failures. | `TestAudit0050SubsetExportsResolveParentAndFieldReferences` |
| 0051 | Filter relationship owners, not their targets. Keep parent scopes separate. | `TestAudit0051FilterRelationshipOwners` |
| 0052 | Resolve references per realm. Avoid repeated reads for known or missing IDs. | `TestAudit0052ScopeReferenceDiscoveryByRealm` |
| 0053 | Validate the report destination before requests. Keep old output during upload and report both write and apply errors. | `TestAudit0053UploadReportPreflight`<br>`TestAudit0053UploadReport`<br>`TestUploadCmdRun_FailedResourceReturnsErrorAfterOutput`<br>`TestUploadCmdRun_ForceKeepsOldOutputDuringRequests` |
| 0054 | Prevent unintended replacement by concurrent writers. Keep write and close errors. Leave stdout open. | CLI: `TestAudit0054FilePublication`<br>Output: `TestAudit0054CloseReporting`<br>Output: `TestAudit0054DirectoryPublication`<br>Output: `TestAudit0054ConcurrentDirectoryExports`<br>Output, Linux, two processes: `TestAudit0054DirectoryPublicationAcrossProcesses` |
| 0055 | Reject invalid deferred settings and ambiguous replacements in preview and upload. | `TestAudit0055DeferredRealmSettingsAndAmbiguousLinksFailBeforePreview` |
| 0056 | MCP accepts fetched relationship bodies and checks body type and confirmation before writes. | `TestAudit0056AcceptFetchedRelationshipBodiesInMCPApply` |
| 0057 | MCP keeps partial apply, fetch and list results with an error indication. | `TestAudit0057ReturnPartialMCPResultsWithErrorIndication` |
| 0058 | Reject malformed or oversized responses. Bound error reads and block writes after oversized lookups. | API: `TestAudit0058APIResponses`<br>API: `TestAudit0058RawJSONResponses`<br>Manifest: `TestAudit0058ApplyRejectsOversizedLookups` |
| 0059 | Fetch reports failed parent and service-account lookups but allows missing optional accounts. | `TestAudit0059FetchParentLookup` |
| 0060 | Automatic refresh and password grants honor time limits and cancellation. The API request gets a separate timeout. | `TestAudit0060ApplyRequestTimeoutToAutomaticTokenRequests`<br>`TestAudit0060AutomaticTokenRequestDeadlines` |
| 0061 | Delete selected links of retained owners. Distinguish deleted, missing and applied links. | `TestAudit0061RetainedRelationshipDeletes` |
| 0062 | Update only the selected policy or permission by ID. Report unsupported routes without duplicate creates. | `TestAudit0062NamedCollectionItemPUT`<br>`TestAudit0062NamedAuthorizationCollectionUpdates` |
| 0063 | Cancel renewal waits. Share rotated tokens only within the same credential, server and realm scope. | `TestAudit0063RespectCancellationAndTokenRotationWhileWaitingForRenewal`<br>`TestAudit0063RenewedFilePairScope`<br>`TestAudit0063RenewedProcessPairScope`<br>Process helper: `TestHelperAudit0063Renew` |
| 0064 | Each page, lookup, linked read and write gets its own timeout. Cancellation stops further requests. | `TestAudit0064RequestTimeout`<br>`TestAudit0064LinkedReadTimeout` |
| 0065 | Publish the generated realm and links together. Preserve the old pair on failure and protect credentials. | `TestAudit0065GeneratedCredentialsStayOwnerOnly`<br>`TestAudit0065GeneratePair` |
| 0066 | Failed vet or unit checks block both outputs. Successful checks permit both from one tag and preserve image tags. | `TestAudit0066ReleasePublicationGate` |
| 0067 | Reject empty live selections and skips. Allow a matching child. | `TestAudit0067LiveResults`<br>`TestLive_ExportMatchesItsRealm` |
| 0068 | Ignore lookup-only objects, but detect missing links, extra requested objects and required read failures. | `TestADR0068RelationshipOnlyCompare` |
| 0069 | Compare full attributes and resolve same-name resources under the declared parent. | `TestAudit0069CompareDeclaredScope` |
| 0070 | Select or infer one comparison realm. Decode relationship paths once. | `TestAudit0070SelectRealmForComparisonInput` |
| 0071 | Pair overlapping duplicates in either order. Detect wrong counts and preserve list order. | `TestAudit0071CompareOverlappingDuplicates` |
| 0072 | Replay explicit empty exports without writes. Reject missing or unsupported upload input. | `TestAudit0072EmptyExportReplay` |
| 0073 | Load optional environment files independently. Preserve precedence and report invalid files without exposing contents. | `TestAudit0073OptionalEnvironmentFilesLoadIndependently`<br>`TestAudit0073InvalidEnvironmentFileIsReportedSafely` |
| 0074 | Limit remote spec downloads by time and size. Keep the active spec on reload failure. | `TestAudit0074RemoteSpecDownloads` |
| 0075 | Read only requested relationship collections. Required read failures prevent unsafe changes. | `TestAudit0075ReconcileReadsOnlyRequestedRelationships`<br>`TestApplyReconcileBadRequestOnRelationshipGet` |
| 0076 | Select `relationship` or `relationships` at depth zero or one. Respect mixed and empty owner filters. | `TestAudit0076StandaloneRelationshipSelectors` |
| 0077 | Preserve parent order, cycle handling and ambiguous-name errors. Resolve membership path names from cached collections without requests. Measure lookup cost as counts grow. | `TestAudit0077ParentAndMembershipNameWork`<br>`TestAudit0077MembershipPaths`<br>`BenchmarkAudit0077OrderParentsFirst`<br>`BenchmarkAudit0077CompareFetchDepth`<br>`BenchmarkAudit0077RelationshipNameID`<br>`BenchmarkAudit0077MembershipPaths` |
| 0078 | MCP tools share one spec and its overrides. Custom builders start with one spec. Failed reloads and in-flight calls retain their prior spec. | API: `TestAudit0078SpecSameVersion`<br>MCP: `TestAudit0078CustomBuilderStartupKeepsOneSpecification`<br>MCP: `TestAudit0078CustomBuilderReloadKeepsOneSpecification`<br>MCP: `TestAudit0078PublishOneSpecificationToAllMCPTools` |
| 0079 | Preflight and invocation reject the same invalid requests before network access. | `TestAudit0079PreflightMatchesInvocation` |
| 0080 | Enforce nullability, empty-value rules and unique arrays only where declared. | `TestAudit0080DeclaredConstraintsOnSuppliedValues` |
| 0081 | CLI preserves response bytes. MCP preserves text. Both retain invocation errors. | CLI: `TestAudit0081InvokePreservesResponseBytesAndErrors`<br>MCP: `TestAudit0081KcInvokePreservesResponseTextAndErrors` |
| 0082 | Keep password bytes and precedence. Distinguish rejected grants from network errors without exposing credentials. | `TestAudit0082AutomaticPasswordGrant` |
| 0083 | Set client token expiry from a positive lifetime. Otherwise keep zero expiry. | `TestAudit0083ClientCredentialsTokenExpiry` |
| 0084 | Report table flush errors. Print the comparison summary first and stop if it fails. | `TestAudit0084TableFlushFailuresAndSummaryFirst` |
| 0085 | Invoke declared HEAD and OPTIONS by path. Reject undeclared verbs and keep GET as default. | `TestAudit0085InvokeAcceptsVerbsDeclaredInExtendedSpec` |
| 0086 | Version and help work without a spec. Commands that need a spec still require it. | `TestAudit0086SpecIsRequiredOnlyByCommandsThatUseIt` |
| 0087 | Report only generated password policies and security defenses. Reject counts above one. | `TestAudit0087RealmSettingCounts` |
| 0088 | Reuse the loaded spec for generation and its summary even if the source changes. | `TestAudit0088GenerateUsesLoadedSpec`<br>`TestServiceGenerateUsesGeneratorBoundary`<br>`TestGenerateBundleTakesRelationshipsFromRegistryKinds` |
| 0089 | Assign deterministic, distinct role filenames even when a name already ends in `-1`. | `TestAudit0089RoleFilenameSuffixes` |

## Additional evidence and limits

- **Coverage:** The table lists every `TestAudit00*`, `TestADR0068` and `BenchmarkAudit` function in the audited tree.
- **0054:** `TestAudit0054DirectoryPublicationAcrossProcesses` (Linux only) starts a second process. It must not replace the directory outputs of the first exporter, before or after the final recheck.
- **0063:** Subcase `same_server_realm_expired_replacement` in `TestAudit0063RespectCancellationAndTokenRotationWhileWaitingForRenewal` covers a renewed token that is already expired. `TestAudit0063RenewedProcessPairScope` covers process-only pairs (same scope, other server, other realm, process override).
- **0066:** The test reads the release workflow and simulates its job dependencies. The release workflow was not executed.
- **0067:** The unit test uses captured output, including a parent `PASS` with `[no tests to run]` and a separate skip case. On both servers the [live selector checks](#0067-live-selectors) rejected missing tests and accepted the matching `master` child.
- **0068:** The relationship-only comparison passed on both bundled specs (ADR log lines 38702 and 105705).
- **0077:** All four benchmarks were measured before and after the change at 100, 400 and 1,600 siblings or memberships, with the same `-benchtime=3x`. Results and limits are in [Intermediate results](#intermediate-results-at-ac60020).
- **0089:** No `BenchmarkAudit0089` function exists. The temporary `measure-local` runner selection named `77|89`, but only 0077 matched. `repeated_base_allocations` requires fewer than three times as many allocations for 512 repeated roles as for 256. This measures allocations, not elapsed time.

## Intermediate results at `ac60020`

These focused checks and measurements used the working tree at `ac60020` with later fixes still uncommitted. They are separate from the [final gates](#final-results).

All runs used the guarded container (about 2 GB limit, swap off). Each log reports `oom=0` and `oom_kill=0`. No test or build ran directly on the host.

### Focused tests

- Log: `tmp/audit49-acceptance-final.log`, line 3644 (exit status 0; shared peak 2080382976 bytes; `max=1316`).
- Command: focused `-v` run of `^Test(Audit00|ADR0068|ApplyRelationshipConflictHandledAsSuccess|ApplyReconcileBadRequestOnRelationshipGet|OperationContextIgnoresParentDeadline)` in every root-module package, with `-p 1 -count=1`.
- Focused result: 75 top-level tests passed, 0 failed, 0 skipped. The 75 are 72 numbered tests (71 `TestAudit00*` and `TestADR0068RelationshipOnlyCompare`) and these three named tests:
  - `TestApplyRelationshipConflictHandledAsSuccess`
  - `TestApplyReconcileBadRequestOnRelationshipGet`
  - `TestOperationContextIgnoresParentDeadline`
- Limit: this is a selection by name, not the `unit` gate. `TestAudit0067LiveResults` (in `ci/`) is not in it. No live server, race or `adr` bundled-spec run is included.

### 0077 benchmarks

- Setup: `linux/amd64`, `13th Gen Intel(R) Core(TM) i7-13700K`, `-2` suffix (two CPUs) in the guarded container, `-benchtime=3x` (3 iterations, one run per case), `-benchmem`. Sizes: siblings for `OrderParentsFirst` and `CompareFetchDepth`; memberships for `RelationshipNameID` and `MembershipPaths`.
- After: `tmp/audit49-perf-terminal.log:7–18,63` (exit status 0, `max=0`).
- Before: lines 10–18 and 64 of `tmp/audit49-perf-before.log` for the first three benchmarks. `BenchmarkAudit0077MembershipPaths` comes from `tmp/audit49-perf-path-before.log:17–19`. That baseline already had the helper optimization, so it is a later starting point than the full change.
- Ratio is before divided by after.

| Benchmark | Size | Before (ns/op) | After (ns/op) | Ratio |
| --- | ---: | ---: | ---: | ---: |
| OrderParentsFirst | 100 | 3743182 | 794217 | 4.71 |
| OrderParentsFirst | 400 | 9217304 | 1525187 | 6.04 |
| OrderParentsFirst | 1600 | 217119875 | 7841924 | 27.69 |
| CompareFetchDepth | 100 | 3920997 | 903101 | 4.34 |
| CompareFetchDepth | 400 | 19962902 | 2121931 | 9.41 |
| CompareFetchDepth | 1600 | 180716418 | 11216006 | 16.11 |
| RelationshipNameID | 100 | 358284 | 9841 | 36.41 |
| RelationshipNameID | 400 | 12508687 | 27181 | 460.2 |
| RelationshipNameID | 1600 | 168467131 | 107077 | 1573.33 |
| MembershipPaths | 100 | 3072476 | 1539329 | 2 |
| MembershipPaths | 400 | 6558591 | 2022313 | 3.24 |
| MembershipPaths | 1600 | 55084055 | 9511707 | 5.79 |

Limits. This is no general speed claim.

- One run of 3 iterations per case. No repeats, no variance and no statistical test. Before and after come from different runs in a shared container.
- The first-baseline benchmarks and the path benchmark have different starting points (see above).
- Run-to-run spread is visible. The path baseline already had the helper optimization. Its `OrderParentsFirst` result at 100 is 1167104 ns/op (line 8), against 794217 in the final run.
- Inputs are synthetic and sized as above. One CPU model, no other sizes, no network or Keycloak server.
- Allocations and bytes per operation are in the logs. `RelationshipNameID` allocations fell (100 to 4 at 100 memberships). The ordering and comparison benchmarks allocate about 1 to 3 percent more bytes per operation (for example 12132138 to 12294394 B/op for `OrderParentsFirst` at 1600).
- Reproduce with the same guarded container and these settings: `go test -p 1 -count=1 -run ^$ -bench '^BenchmarkAudit00(77|89)' -benchtime=3x -benchmem -timeout 5m ./pkg/manifest ./pkg/output .` (quote the regular expression). The runs used a temporary runner selection. The packages `./pkg/output` and `.` have no matching benchmark. Do not run it directly on the host.

### 0067 live selectors

After the fix in `ci/live_result.go`, the lead ran each selector once per server with `go test -p 1 -count=1 -run "$CI_RUN" -v -timeout 60m ./pkg/manifest/` in the guarded container.

| Selector | Keycloak | Log and lines | Exit |
| --- | --- | --- | --- |
| `^TestLive_ExportMatchesItsRealm$/^missing$` | 26.6.2 | `tmp/audit49-post-0067-2662-child.log` | 1: no tests to run, rejected |
| `^TestLive_NoSuchAudit0067Test$` | 26.6.2 | `tmp/audit49-post-0067-2662-top.log` | 1: no tests to run, rejected |
| `^TestLive_ExportMatchesItsRealm$/^missing$` | 26.7.1 | `tmp/audit49-post-0067-2671-child.log` | 1: no tests to run, rejected |
| `^TestLive_NoSuchAudit0067Test$` | 26.7.1 | `tmp/audit49-post-0067-2671-top.log` | 1: no tests to run, rejected |
| `^TestLive_ExportMatchesItsRealm$/^master$` | 26.6.2 | `tmp/audit49-post-0067-2662-pass.log:507–508,586` | 0: parent and `master` child passed |
| `^TestLive_ExportMatchesItsRealm$/^master$` | 26.7.1 | `tmp/audit49-post-0067-2671-pass.log:527–528,610` | 0: parent and `master` child passed |

The four rejection logs show the inner `go test` as `ok … [no tests to run]` and an outer exit of 1, as intended. The 26.7.1 pass run reports `max=304`, `oom=0`, `oom_kill=0`. This is a partial check of 0067. It does not replace the `e2e` and `e2e-2662` gates.

### Temporary runner selections

The lead removed the temporary `audit-local`, `measure-local` and `audit-race-local` selections from `ci/main.go` before the final gates. See [Final results](#final-results) for the file check.
