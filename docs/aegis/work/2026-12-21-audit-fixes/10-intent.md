---
type: Task
title: Audit fixes 0041 through 0089
description: Scope, baseline, owner groups, gates and lifecycle for the 49 audit issues.
tags: [audit, issues, plan]
timestamp: 2026-12-21T00:00:00Z
---

# Audit fixes 0041 through 0089

Goal: fix the 49 issues in the [issue ledger](../../../issues/index.md) with a test for each acceptance criterion. Issue 0039 is a separate historical task. Do not change it here.

## TaskStartSnapshot

- Branch `main`, clean tree at `1595d20` (commit "Track audit findings 0041 through 0089 and their acceptance criteria").
- Audited source: `1687f8f`. The issue links refer to that revision.
- Open issues at start: 0039 and 0041–0089. In progress: none.
- Next issue number: `0090`.

## Change necessity

The audit found 49 defects with no fix and no owner. Every issue is high or medium priority except 0088 and 0089. A shared record keeps the owner groups, gates and status rules in one place, because many agents write in one working tree and context can reset. This record is the only carrier. Do not add a plan per slice.

## Read-set

[Issue conventions](../../../issues/issues-conventions.md), the [ledger](../../../issues/index.md), the header and Related code of issues 0041–0089, the [README test section](../../../../README.md#development), `mise-tasks/ci/test.sh`, `ci/main.go` and the [previous record](../2026-12-20-followups/20-checkpoint.md). The [ADRs](../../../adr/index.md) 0001–0005 constrain the fixes.

## Owner groups

One agent owns one group. Groups do not share a production file in the same batch. If a fix needs a file of another group, it waits for that owner. Each issue gets its own new test file, so test files do not overlap.

| Group | Issues | Main production files |
| --- | --- | --- |
| G1 apply | 0041 0042 0043 0044 0045 0055 0061 0062 0075 | `pkg/manifest/apply.go`, both `collection_routes.go` |
| G2 fetch | 0048 0049 0050 0051 0052 0059 0076 0077 | `pkg/manifest/fetch*.go`, `references.go`, `pkg/kcapi/identity.go`, `field_*.go`, registry |
| G3 compare | 0068 0069 0070 0071 | `pkg/manifest/compare.go`, `manifest.go`, `cmd/compare.go` |
| G4 files | 0046 0053 0054 0072 0084 0089 | `cmd/fetch.go`, `cmd/upload.go`, `pkg/output/output.go` |
| G5 generate | 0065 0087 0088 | `cmd/generate.go`, `pkg/realmgen/` |
| G6 auth | 0047 0063 0082 0083 | `pkg/auth/internal/` |
| G7 transport | 0058 0060 0064 0074 0079 0080 0081 0085 | `pkg/kcapi/runtime.go`, `invoke.go`, `contracts.go`, `paging.go`, `errors.go`, `kcapi.go` |
| G8 MCP | 0056 0057 0078 | `pkg/mcpserver/server.go`, `cmd/mcp.go`, `pkg/manifest/service.go` |
| G9 CLI and CI | 0066 0067 0073 0086 | `.github/workflows/release.yml`, `ci/main.go`, `cmd/root.go`, `cmd/version.go` |

The groups hold 9, 8, 4, 6, 3, 4, 8, 3 and 4 issues. The sum is 49. Shared files outside the table: `manifest.go` belongs to G3, `apply.go` to G1 and `cmd/generate.go` to G5. Group G4 changes `cmd/generate.go` (issue 0054) only after G5 ends.

## Batches

The lead plans nine batches. The lead can change them after the RED results. Each batch holds issues of different groups where possible. Issues of one group in one batch go to one owner, in order.

| Batch | Issues |
| --- | --- |
| 1 | 0041 0046 0047 0048 0056 0058 |
| 2 | 0042 0049 0050 0053 0060 0067 |
| 3 | 0043 0051 0054 0057 0074 0079 |
| 4 | 0044 0052 0061 0065 0068 0080 |
| 5 | 0045 0055 0059 0063 0069 0081 |
| 6 | 0062 0064 0070 0072 0078 0082 |
| 7 | 0066 0071 0073 0075 0076 0083 |
| 8 | 0077 0084 0085 0087 |
| 9 | 0086 0088 0089 |

The batches hold 6, 6, 6, 6, 6, 6, 6, 4 and 3 issues. The sum is 49, and each issue appears once. Batches 1–6 are `in-progress` with assignee `lead`. Batches 7–9 are `open`. Code and tests are committed only for 0067, 0047, 0056 and 0074; no issue is closed.

For each batch, work in this order:

1. Test only. Production code stays unchanged. Each test must fail for the stated defect.
2. Production fix. Tests stay unchanged unless review proves them wrong.
3. After the last batch: independent `verification-before-completion` and `ponytail-review` agents. They did not write the code under review.

Batches can overlap for read-only work and independent tests. For batch 5, add tests only after the batch 4 runner takes its source snapshot. For batch 6, add tests only after the batch 5 tests are written. Do not test a file that another agent is changing. Test files and production files use disjoint scopes. Production fixes follow the owner groups. See the [checkpoint](20-checkpoint.md) for current work.

## Gates

Use `git --no-pager` for all Git commands. Only the lead runs checks, using the guarded runner. No other agent runs Go, builds, tests, mise, Dagger or Podman. The lead runs `unit`, `adr`, `race`, `e2e` and `e2e-2662` one at a time with `CI_MEMORY=1984m` and swap off. The runner call is `PATH=/home/cri/.local/share/mise/installs/http-dagger/1.0.0-beta.32:/home/cri/.local/share/mise/installs/go/1.27.5/bin:$PATH CI_MEMORY=1984m bash mise-tasks/ci/test.sh SUITE`. Do not use the automatic mise cleanup. A failed memory or swap check stops the run. A suite that did not run is not evidence. No push, no network use and no new dependency.

## Architecture decision

Use the existing [ADRs](../../../adr/index.md) 0001–0005. The issues approve the changes they need, within their own scope. This includes the schema correction of issue 0056. No ADR changes and no data migration.

## Architecture review triggers

Stop and ask the lead before work continues if a fix needs one of these:

- A change to ADR 0001–0005, or a new ADR. This includes spec-driven access (0001), idempotent apply and explicit delete (0002), export and import round trips (0003), full object coverage (0004) and deduced relationships (0005).
- A public API, flag, exit code, output format or MCP schema change (likely for 0056, 0057, 0078, 0081, 0084).
- A change to the token or environment file format (0047, 0063).
- A change to the registry, the spec files or field rules (0049, 0050, 0062, 0080).
- A new dependency, or a change to the release workflow (0066).

## Rollback

All work is in git commits, with no push. Revert one code commit per group to undo it. To restore deleted issue files, revert the deletion commit. To restore the `open` or `in-progress` status, also revert the closing commit before it. The work needs no data migration. Stop and ask before any change that a revert cannot undo, such as a token file migration.

## Status lifecycle

1. Set `in-progress` and assign `lead` when work starts. Move the issue link from Open to In Progress in the ledger.
2. Commit the implemented code and tests. Do not change issue status in that commit.
3. Close only issues with proof. In a closing commit, set the status `done` and write the hash of the code commit in **Closing commits**. An issue without a passing test for each criterion stays `in-progress`.
4. In a separate commit, delete the done issue files and add each number, title and test to the ledger (see [conventions](../../../issues/issues-conventions.md#lifecycle)). Never reuse a number.
