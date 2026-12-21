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
