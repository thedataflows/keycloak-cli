---
type: Issue
title: Validate upload report output before writing to Keycloak
description: "Reject unusable report paths before upload. If both apply and reporting fail, return both errors."
tags: [issue, audit, upload]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0053: Validate upload report output before writing to Keycloak

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, upload]
- **Assignee**: lead
- **Related**: [Diagnostic record](../aegis/work/2026-12-20-followups/audit-observations.md#three-findings-from-the-original-reviewer-reports), [Command reference](../../README.md#upload)
- **Related code**: [`cmd/upload.go:40–61`](../../cmd/upload.go#L40-L61), [`pkg/output/output.go:24–52`](../../pkg/output/output.go#L24-L52)
- **Closing commits**: none

## Summary

Reject unusable report paths before upload. If both apply and reporting fail, return both errors.

## Details

Earlier diagnostics recorded two GETs and a user POST before a missing output parent or a forced directory caused file creation to fail. In a separate case a POST returned 500, but a report collision hid that error. The initial check only tests existence. Prepare the output safely before apply and retain both failures.

## Acceptance Criteria

- [ ] A missing parent and a directory passed with `--force` fail before any Keycloak request.
- [ ] A late report error and an HTTP 500 both appear in the command error. A late report failure alone also fails the command.
- [ ] A valid report still contains failed apply results. Existing files are not changed without `--force`.

## Out of Scope

- Reverting changes already accepted by Keycloak.

## Notes

Repository audit at `1687f8f`. The linked diagnostic record describes earlier test runs. No new test ran in this audit.
