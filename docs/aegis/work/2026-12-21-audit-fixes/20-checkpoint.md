---
type: Checkpoint
title: Audit fixes checkpoint
description: Final state, source commits and run history for issues 0041 through 0089.
tags: [audit, issues, checkpoint]
timestamp: 2026-12-21T00:00:00Z
---

# Audit fixes checkpoint

Baseline: clean `main` at `1595d20`. See the [intent](10-intent.md) for groups, gates and the status lifecycle.

## Final state

Current result. Run details are in the [evidence index](90-evidence.md). Issue lifecycle is in the [ledger](../../../issues/index.md).

- Source is committed on `main`: `f1ff0eb` (manifest lookups, writes, comparison and reconciliation; also the 0054 publication and 0078 `WithSpec` changes) and `1720da7` (MCP), after `ac60020`. Issue baseline: `1595d20`. Issue 0039 is not part of this work.
- The five final guarded gates `unit`, `adr`, `race`, `e2e` and `e2e-2662` ran in sequence. Each exited 0 with `oom=0` and `oom_kill=0`. The verbose `adr`, `race`, live, CI guard and focused test logs show no skips.
- Test and build files were identical byte for byte before and after the five runs, and after the source commits (303 monitored inputs). The lead checked the `ci/main.go` SHA256 `d287986cce8545316aba1889eeabddf5b360f564aa240fe704cee3cea7bd4444`. The runner does not print it.
- Independent verification and ponytail reviews are done, including the final 0077 fix.
- Guard: unique matching engine IDs at lines 1–2 of each log, `CI_MEMORY=1984m`, `memory.max=2080374784`, swap off. All peaks are below 2 GiB. The `race` and `e2e-2662` peaks were 8192 bytes over `memory.max` as reported.
- Counts:
  - `unit`: vet, nested `TestAudit0067LiveResults` with 5 cases, and 10 root packages. Unit packages did not run verbose.
  - `adr`: 130 top-level tests per spec (26.6.2 and 26.7.4), the same set, including `TestADR0068RelationshipOnlyCompare` for issue 0068.
  - `race`: 95 top-level tests in 5 packages, no race warning.
  - `e2e-2662` and `e2e` (`CI_RUN=^TestLive_`): the same 12 top-level tests each, on Keycloak 26.6.2 and 26.7.1. On both versions, replaying an unchanged export made 0 writes in each case: into an existing realm, after import and via YAML. Changing one client description on purpose made 1 write per version.
- Logs are local, ignored by Git and private: `tmp/audit49-final-{unit,adr,race,2662,2671}.log`.

## History

The sections below record earlier runs at the time they ran. Their remarks on pending, uncommitted or in-progress work were true then and do not describe the final state.

### Commits with code and tests

| Commit | Content |
| --- | --- |
| `5dd6261` | 0067 |
| `8429f73` | 0047 |
| `60173ca` | 0056 |
| `51436fc` | 0074 |
| `85b4ccf` | 0066 |
| `c22ea2d` | 0073 and 0086 |
| `6ab20f8` | 0087 and 0088 library |
| `7afd9e8` | Checkpoint |
| `6c4947c` | 0046, 0053, 0054, 0065, 0084, 0089 and generator help |
| `daa6270` | Token renewal code and checks for 0060, 0063, 0082 and 0083 |
| `e5d25c1` | API checks: invoke, response bounds, declared constraints and raw output |
| `ac60020` | Process lock for the final directory check and publication (0054) |
| `f1ff0eb` | Manifest lookups, writes, comparison and reconciliation; also 0054 publication and 0078 `WithSpec` |
| `1720da7` | MCP reports on failure |

- Corrections that failed in `process-red3` (0063 process-only scope, 0045 failed links, 0058 oversized errors, 0054 disjoint directory race) passed in the focused local run `tmp/audit49-pre-terminal.log`. That run predated the final 0077 membership-path change.
- The shared board reached its 256-task limit. The team reused slots from completed assignments. Check Git history, test names and log names before relying on an old task ID.
- The existing ADRs stay. The 0056 schema correction was in scope. No migration or ADR change.

## 0067 live guard

- Before the change, `CI_RUN=^TestLive_ExportMatchesItsRealm$/^missing$` matched no child on Keycloak 26.6.2. The parent passed and the runner incorrectly exited 0 (`tmp/audit49-red-0067.log:8–12,87`).
- With the inline guard, a missing child and a missing top-level test each gave exit 1 on 26.6.2 and 26.7.1 (`tmp/audit49-green-0067-{2662,2671}-{child,top}.log`). The `master` child passed with exit 0 on both (`tmp/audit49-green-0067-2662-pass.log:576–577,654`, `tmp/audit49-green-0067-2671-pass.log:595–596,678`).
- After extraction to `ci/live_result.go`, the guarded unit run compiled the guard and passed all five `TestAudit0067LiveResults` cases, including `SKIP` (`tmp/audit49-red-b1.log:18–25`). Two reviewers checked each stage (tasks 176/177 and 180/181). The final live gates ran with this guard (see [Final state](#final-state)).

## Batch 1 RED baseline

The guarded unit run exited 1 with exactly six new failures, as expected. These reproduce defects, not verified fixes. `tmp/audit49-red-b1.log` records the engine identity at lines 1–2 and the shared peak of 1759326208 bytes, `oom=0`, `oom_kill=0` and exit status at line 82423.

| Issue | Line | Failure |
| --- | --- | --- |
| 0047 | 41 | Saving tokens erased `KEEP`. |
| 0058 | 289 | Response checks failed for `null`, trailing data, size limits and read errors. |
| 0041 | 48089 | Writes continued after a failed lookup. |
| 0048 | 48991 | Roles with the same name lost their parent distinction. |
| 0056 | 82143 | MCP arguments rejected a fetched relationship body. |
| 0046 | 82232 | Directory exports were partial or retained stale files. |

## Risks at the start

- Several issues name the same file. Group ownership in the [intent](10-intent.md#owner-groups) applied.
- Issues 0056, 0057, 0078 and 0081 could change MCP or output contracts. Architecture review came first.
- Issue 0039 is not part of this work.

## Batch 2 RED and batch 1 verification attempt

`5b6e713` tracks batch 3 work. `5dd6261` contains the 0067 guard. Both guarded unit runs below exited 1 without an OOM kill.

- Batch 2 RED: exactly 11 tests failed as expected. All six batch 1 failures recurred, plus 0053, 0060, 0042, 0049 and 0050 (`tmp/audit49-red-b2.log:1–2,47,86,48709,49818,49988,83164`).
- After the batch 1 changes, none of the six initial failures recurred. The five batch 2 tests still failed. The existing `TestUploadCmdRun_ForceKeepsOldOutputDuringRequests` also failed unexpectedly (`tmp/audit49-green-b1.log:34,141,277–282,47083,47793,47962,79704–79710,79758`). Batch 1 was still unverified at that point.

### Earlier changes

- Commits through `60173ca` (0074 follows in `51436fc`): 0067 code and test `5dd6261`; 0047 code and test `8429f73`; 0056 code and test `60173ca`.
- 0047: `pkg/auth/internal` passed (`tmp/audit49-green-b1.log:290`). 0056: `pkg/mcpserver` passed (same log, line 79705). Tasks 196 and 197 reviewed both without outstanding defects.
- The existing `cmd` upload fixture and the 0053 mocks now return `404` for a missing user and `[]` for an empty collection on `GET`. Both positive controls can reach `POST`.
- Docs: README `fetch` output (0046), token save (0047) and `kc_apply` (0056), and `docs/design/mcp-server.md`. The text describes the code and does not claim completion. 0046 directory export rules are in the README: use a new directory, or one that holds exactly the same set when you use `--force`. No promise of rollback after a crash.

## Batch 3 RED and first review: intermediate results

Both guarded unit runs exited 1 with `oom=0` and `oom_kill=0` (`tmp/audit49-red-b3.log:80360`, `tmp/audit49-red-review1.log:80772`).

- `tmp/audit49-red-b3.log`: only the 12 expected tests failed. These covered batch 3 (0043, 0051, 0054, 0057, 0074, 0079), the 0046 file mode `0600` case (line 80291) and five batch 2 issues (0042, 0049, 0050, 0053, 0060). The corrected 0053 control reached `POST` (line 44). The existing upload test no longer failed.
- `tmp/audit49-red-review1.log`: 0041 sent `DELETE` after only the parent lookup failed (line 47329). 0048 omitted a role whose name matched its ID (48512). 0058 accepted malformed raw JSON (312). 0054 overwrote the winning directory in both collision tests (80671, 80695). Tasks 214–217 cover these fixes.
- 0060: grant requests timed out, but the test checked cancellation before the server recorded it (`tmp/audit49-red-review1.log:135,150,165`). Task 222 changes only test synchronization.

## Follow-up unit runs

Both guarded runs exited 1 without an OOM event. They predate later changes for 0050 and 0053.

- `tmp/audit49-green-transport.log:1–2,80261,80381`: `pkg/mcpserver` passed. The expected acceptance failures caused the nonzero exit.
- `tmp/audit49-green-review1.log:390,80916,80968`: `pkg/kcapi` and `pkg/output` passed, including 0058, 0074, 0079 and the file mode and collision controls. Only the 12 expected acceptance tests in `cmd`, `pkg/manifest` and `pkg/mcpserver` failed.

## Batch 4 RED and review requests

The guarded unit run `tmp/audit49-red-b4.log` exited 1 with `oom=0` and `oom_kill=0` (peak 1967587328 bytes, line 80795). The engine identity is at lines 1–2. It is an intermediate result.

- Only 12 intentional tests failed (lines 54, 89, 267, 47125, 47352, 47525, 48291, 48485, 48745, 48950, 49090, 80692). They are 0054, 0065, 0080, 0042, 0043, 0044 (two tests), 0049, 0051, 0052, 0061 and 0068. The set includes the fourth-batch regressions.
- `pkg/output` passed (line 80743). It holds the reviewed 0046 directory mode and collision changes.
- 0053, 0050, 0041, 0048, 0057, 0058, 0060 and 0079 did not fail in this run. This is not proof that they are fixed.
- `pkg/kcapi` passed at 51436fc in `tmp/audit49-green-review1.log:390`. This verifies 0074 for that package only.
- Reviewers requested more tests for 0041, 0046 and 0053 after this run.

## ID follow-up and batches 5–6 RED

These guarded unit runs each exited 1 with `oom=0` and `oom_kill=0`. They predate the next scope check.

- `tmp/audit49-green-ids.log:80048`: 11 top-level tests failed. The earlier 0042 failure did not recur. This run did not cover the new name collision case.
- `tmp/audit49-red-b5.log:518,80425`: `pkg/kcapi` passed. The 18 expected failures included the 0041, 0046 and 0053 review cases and the revised 0045 verification fixture (`TestApplyRelationshipConflictHandledAsSuccess`, line 557).
- `tmp/audit49-red-b6.log:81170`: 24 top-level tests failed. All six batch 6 tests reproduced their defects (lines 221, 364, 827, 49930, 49979 and 80953).

## Batches 7–9 and later focused runs

All results here are intermediate. Log names use the `tmp/audit49-` prefix. Every run used the shared guard (about 2 GB, swap off) and recorded `oom=0` and `oom_kill=0`. The limit event count (`max`) was above 0 in the runs that report it.

| Log | Line | Result |
| --- | --- | --- |
| `red-b7a.log`, `red-b7b.log`, `red-last.log` | 68977, 5153, 5041 | 9, 21 and 20 failed |
| `green-mid.log`, `green-scope.log`, `unit-mid2.log` | 69446, 69604, 69711 | 14, 19 and 7 failed |
| `progress7.log` to `progress9.log` | 4678, 4591, 4723 | 52, 55 and 58 passed. 10, 7 and 7 failed |
| `review-red2.log` | 4849 | 60 passed, 8 failed, with extra review regressions |
| `scope-recheck.log` | 4611 | 65 passed, 3 failed: `TestApplyReconcileBadRequestOnRelationshipGet`, `TestAudit0044ReconcileMembershipGetCancellation`, `TestAudit0075ReconcileReadsOnlyRequestedRelationships` |
| `extra-race.log` | 673 | Supplemental command and output race run: 25 passed, no skips, exit 0 |
| `reconcile-check.log` | 3654 | 68 passed, 3 failed: `TestAudit0063RenewedProcessPairScope`, `TestAudit0045VerifyMembershipBeforeSuccess`, `TestAudit0058ApplyRejectsOversizedLookups` |
| `process-red3.log` | 3675 | 68 passed, 4 failed: the three above and `TestAudit0054DirectoryPublicationAcrossProcesses` |
| `pre-terminal.log` | 3644 | Focused local selection before the final 0077 correction: 75 top-level tests passed, 0 failed, 0 skipped, exit 0. It includes `TestAudit0064LinkedReadTimeout`, `TestAudit0077MembershipPaths`, `TestAudit0078CustomBuilderStartupKeepsOneSpecification` and `TestADR0068RelationshipOnlyCompare`. No benchmark ran. `TestAudit0067LiveResults` (in `ci/`) is not in it |
| `extra-race-final.log` | 677 | Supplemental race run of `cmd`, `pkg/output`, `pkg/realmgen` and `internal/testutil`: 26 passed, no skips, exit 0, `oom=0`, `oom_kill=0`. It is a snapshot before the final changes |

- The three `scope-recheck` failures did not recur in `reconcile-check` and `process-red3`. The earlier 0075 scoped-read and 0064 budget tests passed.
- Failure causes in `process-red3`: 0063 fails the process-only renewed scope test, 0045 does not name the failed links, 0058 loses the cause of an oversized error, 0054 fails when two processes publish to disjoint directories.
- Issue 0077: `tmp/audit49-perf-before.log:10–18,64` is the baseline for `OrderParentsFirst`, `CompareFetchDepth` and `RelationshipNameID`. `tmp/audit49-perf-path-before.log:17–19` is the separate baseline for `BenchmarkAudit0077MembershipPaths`. The final measurement is recorded below.

### Final focused run and measurements (before the gates)

Guarded runs, `oom=0` and `oom_kill=0` in each. They are intermediate evidence from before the final gates. Details and limits are in the [evidence index](90-evidence.md).

- `tmp/audit49-acceptance-final.log:3644`: exit 0. All 75 top-level focused tests passed on the final implementation, with no skips. They include all 72 numbered root-module tests (71 `TestAudit00*` and `TestADR0068RelationshipOnlyCompare`). `TestAudit0067LiveResults` (in `ci/`) is not in it.
- 0077: `tmp/audit49-perf-terminal.log:7–18,63`, same `-benchtime=3x` as the baselines. Ratios before divided by after, at 100, 400 and 1600: `OrderParentsFirst` 4.71, 6.04, 27.69; `CompareFetchDepth` 4.34, 9.41, 16.11; `RelationshipNameID` 36.41, 460.2, 1573.33; `MembershipPaths` 2, 3.24, 5.79. The `MembershipPaths` baseline (`tmp/audit49-perf-path-before.log:17–19`) already had the helper optimization. One run of 3 iterations per case, one machine, synthetic inputs: no general speed claim.
- 0067 guarded live selectors after the guard: `^TestLive_ExportMatchesItsRealm$/^missing$` and `^TestLive_NoSuchAudit0067Test$` exit 1 with no tests to run, on 26.6.2 and 26.7.1 (`tmp/audit49-post-0067-{2662,2671}-{child,top}.log`). The `master` selector exits 0 on both (`tmp/audit49-post-0067-2662-pass.log:507–508,586`, `tmp/audit49-post-0067-2671-pass.log:527–528,610`).

### Temporary focused runner

- `ci/main.go` had three temporary selections: `audit-local` (focused `-v -run` tests), `measure-local` (`-bench ^BenchmarkAudit00(77|89) -benchtime=3x`) and `audit-race-local` (race run of `TestAudit00` in `cmd`, `pkg/output`, `pkg/realmgen` and `internal/testutil`). Only the lead used them.
- The selections are removed. At that check the SHA256 of `ci/main.go` on disk was `d287986cce8545316aba1889eeabddf5b360f564aa240fe704cee3cea7bd4444` and none of the three names remained. The lead checked this hash later (see [Final state](#final-state)). The final gates used the unmodified runner.

### Recovery record

- An agent truncated `pkg/manifest/apply.go` by mistake and restored it from a snapshot.
- The lead reversed the cancellation-only edits in memory. The SHA256 matched the pre-edit value `3535e36eff12a2e68f4aeca79f9562a1f680655bfdbf3887551ea3fc578d0041`. No change was lost.
- Host commands: the lead ran no Go test or build suite on the host. One test writer reported a `go env GOMODCACHE` call. Do not claim that no host command ran.

## Limits

- Two final peaks were 8192 bytes over `memory.max` as reported, with `oom=0` and `oom_kill=0`.
- The root unit packages ran without verbose output, so their log does not show individual test names or skips. Test names come from the `adr`, `race`, live, CI guard and focused test logs.
- The 0077 timings are one run of 3 iterations on one machine with synthetic inputs. They give no general speed claim.
