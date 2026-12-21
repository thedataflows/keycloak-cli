---
type: Issue
title: Validate deferred realm settings and ambiguous links before preview
description: "A dry run can accept invalid realm settings and show an access removal that real reconciliation suppresses."
tags: [issue, audit, apply]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0055: Validate deferred realm settings and ambiguous links before preview

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, apply]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#upload)
- **Related code**: [`pkg/manifest/apply.go:68–111`](../../pkg/manifest/apply.go#L68-L111), [`pkg/manifest/apply.go:587–600`](../../pkg/manifest/apply.go#L587-L600), [`pkg/manifest/apply.go:227–238`](../../pkg/manifest/apply.go#L227-L238), [`pkg/manifest/references.go:333–345`](../../pkg/manifest/references.go#L333-L345), [`pkg/manifest/references.go:378–383`](../../pkg/manifest/references.go#L378-L383), [`pkg/kcapi/field_rules.go:173–184`](../../pkg/kcapi/field_rules.go#L173-L184)
- **Closing commits**: none

## Summary

A dry run can accept invalid realm settings and show an access removal that real reconciliation suppresses.

## Details

An integer `browserFlow` is dropped before validation and held for a later realm update. A real upload can create objects before rejecting it. Separately, reconciliation records an ambiguous group name but returns a dry-run result before checking the error. Validate deferred fields against the update contract and check resolved errors before success.

## Acceptance Criteria

- [ ] A number for `browserFlow` or a scalar for `defaultRole` fails validation without requests in preview and real upload.
- [ ] When two groups share a replacement name, reconciliation reports ambiguity in both modes and does not plan or send removal of the old membership.
- [ ] Valid deferred settings still apply after their dependencies. Dry runs never write.

## Out of Scope

- Predicting a server failure before sending a valid request.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
