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

- At `5dd6261` on `main`, the 0067 guard is committed. Batches 1–3 are `in-progress` with assignee `lead`. All other issues, including 0039, remain `open`. No issue is closed.
- Batch 1: production fixes are underway (tasks 182–187). Batch 2: the lead started the guarded unit baseline with all eleven tests. The result in `tmp/audit49-red-b2.log` is unchecked.
- Batch 3: prepare tests only for 0043, 0051, 0054, 0057, 0074 and 0079.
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

## Next

1. Before automatic resume, recheck outstanding tasks, jobs, branch, HEAD, working tree and logs. Inspect the batch 2 baseline before starting those fixes.
2. Use `git --no-pager`. Only the lead runs checks, one at a time with the [guarded runner](10-intent.md#gates). Record final results in `90-evidence.md`.
3. Follow the [batch order](10-intent.md#batches). Keep each issue, including 0067, in progress until final evidence covers every acceptance criterion.

## Risks

- Several issues name the same file. Obey the group ownership in the [intent](10-intent.md#owner-groups).
- Issues 0056, 0057, 0078 and 0081 can change MCP or output contracts. Ask for architecture review first.
- Issue 0039 is not part of this work.

## Batch 2 RED and batch 1 verification attempt

`5b6e713` tracks batch 3 work. `5dd6261` contains the 0067 guard. Both guarded unit runs below exited 1 without an OOM kill.

- Batch 2 RED: exactly 11 tests failed as expected. All six batch 1 failures recurred, plus 0053, 0060, 0042, 0049 and 0050 (`tmp/audit49-red-b2.log:1–2,47,86,48709,49818,49988,83164`).
- After the batch 1 changes, none of the six initial failures recurred. The five batch 2 tests still failed. The existing `TestUploadCmdRun_ForceKeepsOldOutputDuringRequests` also failed unexpectedly (`tmp/audit49-green-b1.log:34,141,277–282,47083,47793,47962,79704–79710,79758`). Batch 1 remains unverified.

### Commits and status

No issue is closed. Issue budgets are unchanged.

- Commits through `60173ca`: 0067 code and test `5dd6261`; 0047 code and test `8429f73`; 0056 code and test `60173ca`.
- Existing failed baseline: the whole suite failed while the next cases were RED (`tmp/audit49-green-b1.log`).
- 0047: `pkg/auth/internal` passed (`tmp/audit49-green-b1.log:290`). 0056: `pkg/mcpserver` passed (same log, line 79705). Tasks 196 and 197 reviewed both without outstanding defects. Both stay open.
- 0041, 0046, 0048 and 0058: pending the follow-up reviewer tests 204 and 206–209.
- 0043, 0051, 0054, 0057, 0074 and 0079: tests are in the red-b3 unit run.
- 0060: in progress.
- Docs: README `fetch` output (0046), token save (0047) and `kc_apply` (0056), and `docs/design/mcp-server.md`. The text describes the code and does not claim completion. 0046 directory export rules are in the README: use a new directory, or one that holds exactly the same set when you use `--force`. No promise of rollback after a crash.

### Next checks

1. Correct both upload fixtures (task 198). The existing test and `TestAudit0053UploadReport` returned `[]` for a single-user GET. The client correctly rejected it. Return 404 for the missing user and keep `[]` for the empty collection.
2. Review batch 1 (tasks 196–197). Test that forced directory export preserves mode `0600` on replacement (0046, task 204). The lead must repeat the guarded check.
3. Implement batch 2 fixes (tasks 199–203). Check the batch 3 acceptance tests (tasks 189–194) in a guarded RED run before implementation.

## Batch 3 RED and first review: intermediate results

Both guarded unit runs exited 1 with `oom=0` and `oom_kill=0` (`tmp/audit49-red-b3.log:80360`, `tmp/audit49-red-review1.log:80772`). No issue is closed.

- `tmp/audit49-red-b3.log`: only the 12 expected tests failed. These covered batch 3 (0043, 0051, 0054, 0057, 0074, 0079), the 0046 file mode `0600` case (line 80291) and five batch 2 issues (0042, 0049, 0050, 0053, 0060). The corrected 0053 control reached `POST` (line 44). The existing upload test no longer failed.
- `tmp/audit49-red-review1.log`: 0041 sent `DELETE` after only the parent lookup failed (line 47329). 0048 omitted a role whose name matched its ID (48512). 0058 accepted malformed raw JSON (312). 0054 overwrote the winning directory in both collision tests (80671, 80695). Tasks 214–217 cover these fixes.
- 0060: grant requests timed out, but the test checked cancellation before the server recorded it (`tmp/audit49-red-review1.log:135,150,165`). Task 222 changes only test synchronization.

Batches 1–4 are `in-progress` with assignee `lead`. Prepare tests only for batch 4 (0044, 0052, 0061, 0065, 0068, 0080).
