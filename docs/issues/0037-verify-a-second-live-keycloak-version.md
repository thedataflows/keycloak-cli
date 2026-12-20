---
type: Issue
title: Verify a second live Keycloak version
description: Run the live suite on Keycloak 26.6.2 with its matching OpenAPI spec.
tags: [issue, live]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0037: Verify a second live Keycloak version

- **Type**: task
- **Status**: done
- **Priority**: high
- **Labels**: [live]
- **Assignee**: lead
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md)
- **Related code**: [`ci/main.go`](../../ci/main.go)
- **Closing commits**: `6b503de`

## Summary

Run the live suite on Keycloak 26.6.2 with its matching OpenAPI spec.

## Details

The previous suite used 26.7.1 with the 26.7.4 spec. Offline checks of 26.6.2 do not verify a live server.

## Acceptance Criteria

- [x] Pin the 26.6.2 image by digest and select the 26.6.2 spec. Keep the existing 26.7.1 image and 26.7.4 spec pair.
- [x] Run the full live suite separately for each pair with the guarded runner. Record the actual versions, test counts, failures, skips and memory results.
- [x] Both runs pass without skipped tests or OOM events. Reject unsupported selections without accepting arbitrary images.

## Out of Scope

- Other versions, host servers and changes to memory limits.

## Notes

Both guarded live suites passed all 12 tests. `TestLive_ServerVersion` checked each server and spec pair. `TestADRUserProfileMetadata` covers the replay defect found on 26.6.2. See the [verification report](../adr/followups-2026-12-20.md).
