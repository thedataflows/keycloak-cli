---
type: Issue
title: "ISSUE 0032: Prove dynamic API access"
description: "Verify that the supplied OpenAPI spec controls the requests and responses."
tags: [issue, conformance, api]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0032: Prove dynamic API access

- **Type**: task
- **Status**: done
- **Priority**: high
- **Labels**: [conformance, api]
- **Assignee**: api-proof
- **Related**: [ADR 0001](../adr/0001-spec-driven-dynamic-api-access.md)
- **Related code**: [`pkg/kcapi/conformance_invoke_test.go`](../../pkg/kcapi/conformance_invoke_test.go)
- **Closing commits**: `928cd3b`

## Summary

Verify that the supplied OpenAPI spec controls the requests and responses.

## Details

Run the offline checks with the Keycloak 26.6.2 and 26.7.4 specs.
Compare requests received by a fake server with the path and method pairs in the raw spec. A live server can reject a valid request, so report live results separately.

## Acceptance Criteria

- [x] For each path and method in each spec, `kcapi.Invoke` sends the expected request to the fake server. The test fails on any missing or incorrect pair.
- [x] A test adds a path, query parameter and payload not in the bundled spec. The client sends them without a code change. Tests check declared filters, body formats and responses and reject undeclared requests.
- [x] Source checks find no hard-coded endpoint or path or query parameter names in request construction and no behavior selected by Keycloak version.

## Out of Scope

- Adding operations that the supplied spec does not define.

## Notes

The wire tests reached 401 of 401 operations in 26.6.2 and 413 of 413 in 26.7.4, both before and after parameter renaming. The extension, validation and source checks passed.

Tests: `TestConformance_EveryOperationIsReachable`, `TestADR0001DeclaredVerbs`, `TestADR0001NewOperation`, `TestADR0001RequestLiterals`.

See the [ADR conformance report](../adr/conformance-2026-12-20.md) for the commands, results and limits.
