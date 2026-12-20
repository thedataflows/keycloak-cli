---
type: Issue
title: Investigate live collection errors
description: Explain the two unexpected responses in the live collection probe.
tags: [issue, live]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0038: Investigate live collection errors

- **Type**: task
- **Status**: done
- **Priority**: medium
- **Labels**: [live]
- **Assignee**: lead
- **Related**: [ADR 0004](../adr/0004-full-spec-object-coverage.md)
- **Related code**: [`pkg/manifest/`](../../pkg/manifest/)
- **Closing commits**: `6b503de`

## Summary

Explain the two unexpected responses in the live collection probe.

## Details

TestLive_EveryCollectionTypeIsFetchable reported HTTP 400 for requiredactionconfig and HTTP 403 for globalrequestresult. Neither response proves a successful read.

## Acceptance Criteria

- [x] Compare each probe with a direct request on both live versions. Record the method, path, status and relevant response detail without credentials.
- [x] Vary the relevant prerequisite or permission. Show a successful control where possible, or document the limit and what remains unknown.
- [x] Tests detect changes to the expected responses and reject unrelated errors. Separate unavailable reads from successes and report any client defect.

## Out of Scope

- Blanket status exemptions, production access and permission changes outside disposable servers.

## Notes

`TestLive_EveryCollectionTypeIsFetchable` matched the direct responses. Both versions returned 400 for `delete_account`. Only 26.7.1 denied the `master-realm` node check with 403. Neither error counts as a successful read. See the [verification report](../adr/followups-2026-12-20.md).
