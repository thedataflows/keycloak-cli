---
type: Issue
title: "ISSUE 0024: Reject redirected writes that do not update Keycloak"
description: "Report a redirected write as a failure rather than accepting a successful login page."
tags: [issue, transport, apply]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0024: Reject redirected writes that do not update Keycloak

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [transport, apply]
- **Assignee**: red-transport
- **Related**: [ADR 0002](../adr/0002-idempotent-apply-explicit-delete.md)
- **Related code**: [`pkg/kcapi/runtime.go`](../../pkg/kcapi/runtime.go), [`pkg/kcapi/invoke.go`](../../pkg/kcapi/invoke.go), [`pkg/manifest/admin_test.go`](../../pkg/manifest/admin_test.go)
- **Closing commits**: `04414f6`

## Summary

Report a redirected write as a failure rather than accepting a successful login page.

## Details

Audit finding 13 at `738def5`.

An HTTP 302 can change a PUT into a GET. A final 200 response from a login page does not mean that Keycloak accepted the update.

## Acceptance Criteria

- [x] A test server redirects a PUT to a login page that would return 200. The update reports one failure and no success.
- [x] The client does not follow a state-changing request as a GET. A direct successful write still succeeds.

## Out of Scope

- Changing the redirect policy of ordinary read requests.

## Notes

Verified by `TestAuditInvokeRejectsRedirectedWrite`, `TestAuditApplyRejectsRedirectedWrite`.
