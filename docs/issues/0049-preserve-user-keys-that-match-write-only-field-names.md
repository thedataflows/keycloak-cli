---
type: Issue
title: Preserve user keys that match write-only field names
description: "Keep user attributes and client IDs named `credentials` in canonical exports. They are not password data."
tags: [issue, audit, export]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0049: Preserve user keys that match write-only field names

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [audit, export]
- **Assignee**: lead
- **Related**: [ADR 0003](../adr/0003-idempotent-export-import-round-trip.md)
- **Related code**: [`pkg/kcapi/field_overrides.go:29–45`](../../pkg/kcapi/field_overrides.go#L29-L45), [`pkg/kcapi/knowledge.go:221–228`](../../pkg/kcapi/knowledge.go#L221-L228), [`pkg/kcapi/identity.go:75–84`](../../pkg/kcapi/identity.go#L75-L84), [`pkg/manifest/manifest.go:264–269`](../../pkg/manifest/manifest.go#L264-L269), [`pkg/manifest/apply.go:835–851`](../../pkg/manifest/apply.go#L835-L851), [`pkg/manifest/apply.go:1703–1726`](../../pkg/manifest/apply.go#L1703-L1726), [`keycloak-oapi/26.7.4.spec.json:23052–23060`](../../keycloak-oapi/26.7.4.spec.json#L23052-L23060)
- **Closing commits**: `e5d25c1`, `f1ff0eb`

## Summary

Keep user attributes and client IDs named `credentials` in canonical exports. They are not password data.

## Details

Give a user `clientRoles: {credentials: [reader]}` and an attribute named `credentials`. The server-managed field filter preserves these maps, but the next pass deletes each nested key named `credentials`. The same name-only checks also run during apply. Match write-only fields by their location and resource type. Do not exempt real secrets inside configuration maps.

## Acceptance Criteria

- [x] Canonical JSON and YAML keep the attribute and the role list for that client ID. The raw input does not change.
- [x] A replay of these keys alone does not trigger a write-only warning or an extra update.
- [x] Real user credentials, client secrets and identity provider `config.clientSecret` stay out of exports and comparison reports.

## Out of Scope

- Changing the rule for an explicit credential rotation.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
