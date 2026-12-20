---
type: Issue
title: "ISSUE 0026: Enforce a shared 2 GiB test memory limit"
description: "Keep the complete test workload within one kernel-enforced 2 GiB budget. This is the first operational priority."
tags: [issue, ci, memory]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0026: Enforce a shared 2 GiB test memory limit

- **Type**: bug
- **Status**: done
- **Priority**: critical
- **Labels**: [ci, memory]
- **Assignee**: isolate
- **Related**: none
- **Related code**: [`mise-tasks/ci/test.sh`](../../mise-tasks/ci/test.sh), [`ci/main.go`](../../ci/main.go), [`internal/testutil/limit_linux.go`](../../internal/testutil/limit_linux.go)
- **Closing commits**: `04414f6`

## Summary

Keep the complete test workload within one kernel-enforced 2 GiB budget. This is the first operational priority.

## Details

Audit finding 15 at `738def5`.

The engine defaults to 6 GiB and the host command has a separate allowance. The test watchdog samples individual processes. An increase in engine peak memory after a run cannot prove which engine the task selected before it ran.

## Acceptance Criteria

- [x] The task rejects a budget above 2 GiB. The host runner, Podman Dagger engine, test processes and disposable Keycloak share the enforced budget with swap off.
- [x] Before any test starts, the task verifies the selected engine and the active cgroup limits. A mismatch prevents execution.
- [x] Cleanup applies from engine startup, including guard failure. Report the measured peak and exit status of contained unit and live runs.

## Out of Scope

- Deliberate over-allocation, host test runs, or changes to unrelated services.

## Notes

Verified by `ci:test unit`, `ci:test race`, `ci:test e2e`.

The runner rejected `CI_MEMORY=3g` and a mismatched engine before testing. The unit, race and live suites shared a limit of 2,080,374,784 bytes with swap off. Their peaks were 2,080,374,784, 2,080,378,880 and 1,707,184,128 bytes, respectively. All exited with status 0 and no OOM events or kills.
