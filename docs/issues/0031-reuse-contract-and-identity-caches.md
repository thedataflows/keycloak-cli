---
type: Issue
title: "ISSUE 0031: Reuse contract and identity caches"
description: "Avoid repeated construction of the operation catalog and remove the second identity cache from the manifest service."
tags: [issue, performance, validation]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0031: Reuse contract and identity caches

- **Type**: task
- **Status**: done
- **Priority**: low
- **Labels**: [performance, validation]
- **Assignee**: red-proof
- **Related**: none
- **Related code**: [`pkg/kcapi/contracts.go`](../../pkg/kcapi/contracts.go), [`pkg/kcapi/resolver.go`](../../pkg/kcapi/resolver.go), [`pkg/kcapi/identity.go`](../../pkg/kcapi/identity.go), [`pkg/manifest/service.go`](../../pkg/manifest/service.go)
- **Closing commits**: `04414f6`

## Summary

Avoid repeated construction of the operation catalog and remove the second identity cache from the manifest service.

## Details

Audit finding 20 at `738def5`.

Batch validation builds contracts, then builds them again for each resource. The service also caches identities without a lock, although the spec already provides a synchronized cache.

## Acceptance Criteria

- [x] A test counts one catalog build per spec during validation of 1,000 non-delete resources. Indexed validation errors stay unchanged.
- [x] Two simultaneous calls on one service use the spec identity cache. A contained race-detector run reports no race.

## Out of Scope

- Adding another cache, changing validation rules or raising memory limits.

## Notes

Verified by `TestAuditValidateResourcesBuildsOneCatalog`, `TestAuditConcurrentServiceIdentity`.

Count-mode coverage showed one resolver build for 3,000 validations in three batches. The test fixture built a separate catalog during setup. The race detector found no race in concurrent service calls.
