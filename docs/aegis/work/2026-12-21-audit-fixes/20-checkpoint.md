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

- HEAD is `51436fc` on `main`. `566f9f3` records the plan through batch 4 and `96a7375` tracks batch 5. In the working tree, batches 1–6 are `in-progress` with assignee `lead`. Batches 7–9 remain `open`. All issues stay `open` or `in-progress`. No audit issue is closed.
- Commits with code and tests so far: 0067=`5dd6261`, 0047=`8429f73`, 0056=`60173ca`, 0074=`51436fc`. Other changes are uncommitted in the working tree and are not verified.
- The guarded batch 4 RED run is done (see [Batch 4 RED](#batch-4-red-and-review-requests)). Tasks 234–235 reviewed the changes since `566f9f3`. Tasks 250–252 add the tests that they requested.
- Active product changes: 0049, 0051, 0068, 0080. Test and production work use disjoint files.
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
- 0042 was edited during the run. Its next check is `tmp/audit49-green-ids.log`.
- Reviewers 234–235 asked for more tests: 0041 named parent list errors (task 250), 0046 linked directory (task 252) and 0053 both errors with continuation (task 251).

## Batch 5 and batch 6 status

- Batch 5 (0045, 0055, 0059, 0063, 0069, 0081): tests are tasks 237–242. The lead reports them ready. At this write, task 242 (0081) was still open on the board.
- Batch 6 (0062, 0064, 0070, 0072, 0078, 0082): status and index are set to `in-progress`. Write its tests only after the batch 5 tests are written. Production changes follow the owner groups. Tests and production never share a file.

## Next

On resume, check the branch, HEAD, working tree, jobs and tasks. Read `tmp/audit49-green-ids.log` for 0042 and the active changes for 0049, 0051, 0068 and 0080. Then add the batch 6 tests. Only the lead runs checks, one at a time with the [guarded runner](10-intent.md#gates) and swap off. A suite that did not run is not evidence.
