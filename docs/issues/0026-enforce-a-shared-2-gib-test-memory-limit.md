---
type: Issue
title: "ISSUE 0026: Enforce a shared 2 GiB test memory limit"
description: "Keep the complete test workload within one kernel-enforced 2 GiB budget. This is the first operational priority."
tags: [issue, ci, memory]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0026: Enforce a shared 2 GiB test memory limit

- **Type**: bug
- **Status**: in-progress
- **Priority**: critical
- **Labels**: [ci, memory]
- **Assignee**: isolate
- **Related**: none
- **Related code**: [`mise-tasks/ci/test.sh`](../../mise-tasks/ci/test.sh), [`ci/main.go`](../../ci/main.go), [`internal/testutil/limit_linux.go`](../../internal/testutil/limit_linux.go)
- **Closing commits**: none

## Summary

Keep the complete test workload within one kernel-enforced 2 GiB budget. This is the first operational priority.

## Details

Audit finding 15 at `738def5`.

The engine defaults to 6 GiB and the host command has a separate allowance. The test watchdog samples individual processes. An increase in engine peak memory after a run cannot prove which engine the task selected before it ran.

## Acceptance Criteria

- [ ] The task rejects a budget above 2 GiB. The host runner, Podman Dagger engine, test processes and disposable Keycloak share the enforced budget with swap off.
- [ ] Before any test starts, the task verifies the selected engine and the active cgroup limits. A mismatch prevents execution.
- [ ] Cleanup applies from engine startup, including guard failure. Report the measured peak and exit status of contained unit and live runs.

## Out of Scope

- Deliberate over-allocation, host test runs, or changes to unrelated services.
