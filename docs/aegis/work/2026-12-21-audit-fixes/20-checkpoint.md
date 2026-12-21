---
type: Checkpoint
title: Audit fixes checkpoint
description: Current state, next step and open risks for issues 0041 through 0089.
tags: [audit, issues, checkpoint]
timestamp: 2026-12-21T00:00:00Z
---

# Audit fixes checkpoint

Baseline: clean `main` at `1595d20`. See the [intent](10-intent.md) for groups, gates and the status lifecycle.

## State

- `main` at `04d0153`, which tracks the final 13 issues. All 49 audit issues are `in-progress` with assignee `lead`. No issue is closed. Batches 1–6 remain active. Batches 7–9 cover the remaining 13 issues. Issue 0039 is unchanged and stays open.
- Commits with code and tests so far: 0067=`5dd6261`, 0047=`8429f73`, 0056=`60173ca`, 0074=`51436fc`. Other changes are uncommitted in the working tree and are not verified.
- Corrections are in progress for 0041 (named parent list failure), 0046 (linked directory) and 0053 (both errors when upload continues). The 0042 name collision test and the `green-scope` follow-up still need verification.
- The shared board reached its 256-task limit. The team reuses slots from completed assignments. Check Git history, test names and log names before relying on an old task ID.
- Keep the existing ADRs. The 0056 schema correction is in scope. No migration or ADR change.

## 0067 live guard

- Before the change, `CI_RUN=^TestLive_ExportMatchesItsRealm$/^missing$` matched no child on Keycloak 26.6.2. The parent passed and the runner incorrectly exited 0 (`tmp/audit49-red-0067.log:8–12,87`).
- With the inline guard, a missing child and a missing top-level test each gave exit 1 on 26.6.2 and 26.7.1 (`tmp/audit49-green-0067-{2662,2671}-{child,top}.log`). The `master` child passed with exit 0 on both (`tmp/audit49-green-0067-2662-pass.log:576–577,654`, `tmp/audit49-green-0067-2671-pass.log:595–596,678`).
- After extraction to `ci/live_result.go`, the guarded unit run compiled the guard and passed all five `TestAudit0067LiveResults` cases, including `SKIP` (`tmp/audit49-red-b1.log:18–25`). Two reviewers checked each stage (tasks 176/177 and 180/181). Both full live suites are still required.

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

## Risks

- Several issues name the same file. Obey the group ownership in the [intent](10-intent.md#owner-groups).
- Issues 0056, 0057, 0078 and 0081 can change MCP or output contracts. Ask for architecture review first.
- Issue 0039 is not part of this work.

## Batch 2 RED and batch 1 verification attempt

`5b6e713` tracks batch 3 work. `5dd6261` contains the 0067 guard. Both guarded unit runs below exited 1 without an OOM kill.

- Batch 2 RED: exactly 11 tests failed as expected. All six batch 1 failures recurred, plus 0053, 0060, 0042, 0049 and 0050 (`tmp/audit49-red-b2.log:1–2,47,86,48709,49818,49988,83164`).
- After the batch 1 changes, none of the six initial failures recurred. The five batch 2 tests still failed. The existing `TestUploadCmdRun_ForceKeepsOldOutputDuringRequests` also failed unexpectedly (`tmp/audit49-green-b1.log:34,141,277–282,47083,47793,47962,79704–79710,79758`). Batch 1 remains unverified.

### Earlier changes

- Commits through `60173ca` (0074 follows in `51436fc`): 0067 code and test `5dd6261`; 0047 code and test `8429f73`; 0056 code and test `60173ca`.
- 0047: `pkg/auth/internal` passed (`tmp/audit49-green-b1.log:290`). 0056: `pkg/mcpserver` passed (same log, line 79705). Tasks 196 and 197 reviewed both without outstanding defects.
- The existing `cmd` upload fixture and the 0053 mocks now return `404` for a missing user and `[]` for an empty collection on `GET`. Both positive controls can reach `POST`.
- Docs: README `fetch` output (0046), token save (0047) and `kc_apply` (0056), and `docs/design/mcp-server.md`. The text describes the code and does not claim completion. 0046 directory export rules are in the README: use a new directory, or one that holds exactly the same set when you use `--force`. No promise of rollback after a crash.

## Batch 3 RED and first review: intermediate results

Both guarded unit runs exited 1 with `oom=0` and `oom_kill=0` (`tmp/audit49-red-b3.log:80360`, `tmp/audit49-red-review1.log:80772`). No issue is closed.

- `tmp/audit49-red-b3.log`: only the 12 expected tests failed. These covered batch 3 (0043, 0051, 0054, 0057, 0074, 0079), the 0046 file mode `0600` case (line 80291) and five batch 2 issues (0042, 0049, 0050, 0053, 0060). The corrected 0053 control reached `POST` (line 44). The existing upload test no longer failed.
- `tmp/audit49-red-review1.log`: 0041 sent `DELETE` after only the parent lookup failed (line 47329). 0048 omitted a role whose name matched its ID (48512). 0058 accepted malformed raw JSON (312). 0054 overwrote the winning directory in both collision tests (80671, 80695). Tasks 214–217 cover these fixes.
- 0060: grant requests timed out, but the test checked cancellation before the server recorded it (`tmp/audit49-red-review1.log:135,150,165`). Task 222 changes only test synchronization.

## Follow-up unit runs

Both guarded runs exited 1 without an OOM event. They predate later changes for 0050 and 0053.

- `tmp/audit49-green-transport.log:1–2,80261,80381`: `pkg/mcpserver` passed. The expected acceptance failures caused the nonzero exit.
- `tmp/audit49-green-review1.log:390,80916,80968`: `pkg/kcapi` and `pkg/output` passed, including 0058, 0074, 0079 and the file mode and collision controls. Only the 12 expected acceptance tests in `cmd`, `pkg/manifest` and `pkg/mcpserver` failed.

## Batch 4 RED and review requests

The guarded unit run `tmp/audit49-red-b4.log` exited 1 with `oom=0` and `oom_kill=0` (peak 1967587328 bytes, line 80795). The engine identity is at lines 1–2. It is an intermediate result and closes no issue.

- Only 12 intentional tests failed (lines 54, 89, 267, 47125, 47352, 47525, 48291, 48485, 48745, 48950, 49090, 80692). They are 0054, 0065, 0080, 0042, 0043, 0044 (two tests), 0049, 0051, 0052, 0061 and 0068. The set includes the fourth-batch regressions.
- `pkg/output` passed (line 80743). It holds the reviewed 0046 directory mode and collision changes.
- 0053, 0050, 0041, 0048, 0057, 0058, 0060 and 0079 did not fail in this run. This is not proof that they are fixed.
- `pkg/kcapi` passed at 51436fc in `tmp/audit49-green-review1.log:390`. This verifies 0074 for that package only.
- The 0042 changes were in progress during this run. Reviewers requested more tests for 0041, 0046 and 0053.

## ID follow-up and batches 5–6 RED

These guarded unit runs each exited 1 with `oom=0` and `oom_kill=0`. They predate the next scope check.

- `tmp/audit49-green-ids.log:80048`: 11 top-level tests failed. The earlier 0042 failure did not recur. This run did not cover the new name collision case.
- `tmp/audit49-red-b5.log:518,80425`: `pkg/kcapi` passed. The 18 expected failures included the 0041, 0046 and 0053 review cases and the revised 0045 verification fixture (`TestApplyRelationshipConflictHandledAsSuccess`, line 557).
- `tmp/audit49-red-b6.log:81170`: 24 top-level tests failed. All six batch 6 tests reproduced their defects (lines 221, 364, 827, 49930, 49979 and 80953).

## Batches 7–9 intermediate results

These are intermediate results. They close no issue. Log names use the `tmp/audit49-` prefix. Each run used the same shared memory guard of 1984m, with no OOM event recorded. No Go command ran directly on the host.

| Log | Line | Result |
| --- | --- | --- |
| `green-scope.log` | 69604 | 19 failed, including name collisions |
| `green-mid.log` | 69446 | 14 failed |
| `red-b7a.log` | 68977 | 9 failed |
| `red-b7b.log` | 5153 | 21 failed, 39 passed |
| `red-last.log` | 5041 | 20 failed, 42 passed |
| `progress7.log` | 4678 | 52 passed, 10 failed |
| `progress8.log` | 4591 | 55 passed, 7 failed |
| `progress9.log` | 4723 | 58 passed, 7 failed |
| `unit-mid2.log` | 69711 | The same seven failed |
| `review-red2.log` | 4849 | 60 passed, 8 failed, with extra review regressions after the first corrections |

- Issue 0077: `tmp/audit49-perf-before.log:10–18,64` measured the benchmark before the change. The measurement after the change is not done.
- Active owner edits: 0044 and 0064, 0046 and 0054, 0050, 0063, 0078.

### Temporary focused runner

- `ci/main.go` has an uncommitted change. It adds `audit-local` (focused `-v -run` tests) and `measure-local` (`-bench ^BenchmarkAudit00(77|89) -benchtime=3x`).
- The runner is temporary. Remove the change and check that the SHA256 of `ci/main.go` is `d287986cce8545316aba1889eeabddf5b360f564aa240fe704cee3cea7bd4444` before the final suites. The final checks use the unmodified guarded runner.

### Recovery record

- An agent truncated `pkg/manifest/apply.go` by mistake. The agent restored it from a snapshot.
- The lead independently reversed the cancellation-only edits in memory. The SHA256 matched the pre-edit value `3535e36eff12a2e68f4aeca79f9562a1f680655bfdbf3887551ea3fc578d0041` byte for byte. No change was lost.

## Next

1. Check the branch, HEAD, working tree, jobs and current assignments.
2. Finish 0075, then 0077. Measure 0077 after the change and compare with `tmp/audit49-perf-before.log`.
3. Resolve the open review gaps. Reproduce each failure before changing production code.
4. Remove the temporary `ci/main.go` change and check its hash (see above).
5. Full gates remain pending: `unit`, `adr`, `race`, `e2e` and `e2e-2662`. Only the lead runs checks, one at a time with the [guarded runner](10-intent.md#gates) and swap off.
