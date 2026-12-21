---
type: Issue
title: Limit reconciliation reads to requested relationships
description: "Reconciling one membership can read unrelated owners and fail on an unrelated collection."
tags: [issue, audit, apply]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0075: Limit reconciliation reads to requested relationships

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, apply]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#upload)
- **Related code**: [`pkg/manifest/apply.go:207–225`](../../pkg/manifest/apply.go#L207-L225), [`pkg/manifest/fetch_relationships.go:38–66`](../../pkg/manifest/fetch_relationships.go#L38-L66), [`pkg/manifest/fetch_relationships.go:76–108`](../../pkg/manifest/fetch_relationships.go#L76-L108), [`pkg/manifest/apply_reconcile_e2e_test.go:152–202`](../../pkg/manifest/apply_reconcile_e2e_test.go#L152-L202)
- **Closing commits**: none

## Summary

Reconciling one membership can read unrelated owners and fail on an unrelated collection.

## Details

The initial read passes no filter. Every pattern and parent in the realm is visited before the desired parent check. A 500 for an unrelated organization can block an update for Alice. Use the resolved parent and kind to read the matching collections only. Revisit the test that expects unrelated failures.

## Acceptance Criteria

- [ ] Count requests for one membership with many other owners. Adding unrelated owners does not increase relationship reads.
- [ ] An unrelated endpoint failure cannot block the update. A required read failure still prevents unsafe removal.
- [ ] Explicit deletes and bulk lists keep their current scope.

## Out of Scope

- Caching live memberships between commands.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
