---
type: Issue
title: Investigate live collection errors
description: Explain the two unexpected responses in the live collection probe.
tags: [issue, live]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0038: Investigate live collection errors

- **Type**: task
- **Status**: open
- **Priority**: medium
- **Labels**: [live]
- **Assignee**: none
- **Related**: [ADR 0004](../adr/0004-full-spec-object-coverage.md)
- **Related code**: [`pkg/manifest/`](../../pkg/manifest/)
- **Closing commits**: none

## Summary

Explain the two unexpected responses in the live collection probe.

## Details

TestLive_EveryCollectionTypeIsFetchable reported HTTP 400 for requiredactionconfig and HTTP 403 for globalrequestresult. Neither response proves a successful read.

## Acceptance Criteria

- [ ] Compare each probe with a direct request on both live versions. Record the method, path, status and relevant response detail without credentials.
- [ ] Vary the relevant prerequisite or permission. Show a successful control where possible, or document the limit and what remains unknown.
- [ ] Tests detect changes to the expected responses and reject unrelated errors. Separate unavailable reads from successes and report any client defect.

## Out of Scope

- Blanket status exemptions, production access and permission changes outside disposable servers.
