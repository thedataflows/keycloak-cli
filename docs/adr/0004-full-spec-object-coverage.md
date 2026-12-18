---
type: ADR
title: Full coverage of the objects in the spec
description: The library covers all Keycloak objects that the OpenAPI spec defines, dynamically.
tags: [adr, openapi, coverage, catalog]
timestamp: 2026-12-18T00:00:00Z
---

# ADR 0004: Full coverage of the objects in the spec

- **Status**: accepted
- **Date**: 2026-12-18
- **Supersedes**: none
- **Superseded by**: none
- **Related**: [ADR 0001](0001-spec-driven-dynamic-api-access.md), [ADR 0005](0005-deduced-relationships-from-admin-guide.md)

## Context

Keycloak adds object types in almost each version, for example
organizations and workflows. A list of supported types in the code is
always behind the server. The [README](../../README.md#supported-resources)
says that the tool finds the resource types in the spec and makes a
contract for each type. The [kcapi design](../design/kcapi-library.md)
says that no operation is limited to the types that the manifest flows
support.

## Decision

ALL and ANY Keycloak object is covered, as the OpenAPI definition
says, dynamically, also objects that are not directly related to each
other.

This rule forbids:

- A hard-coded list of supported object types.
- An object type of the spec that has no contract, or that fetch and
  apply ignore without a message.
- Coverage that depends on a relationship. An object type with no
  parent and no child in the graph is covered as all other types are.
- A code change as the condition for a new object type that a new spec
  defines.

## Consequences

- A new object type in a new spec is usable immediately.
- The library cannot use special code for one object type. It must
  find the identity field, the parent, and the CRUD operations of each
  type in the spec, or in the registry of
  [ADR 0005](0005-deduced-relationships-from-admin-guide.md).
- Some spec paths do not have a regular CRUD shape. The library must
  have a general rule for them, or report them. It must not drop them
  silently.
- The tests must list the object types from the spec, not from a fixed
  list.

## Compliance check

A test lists all resources of the spec and makes sure that each
resource has a contract. Each spec resource that has no contract must
be in the test output with the cause, and the test fails.

A second test adds a new resource to a copy of the spec. The resource
has no relationship to an other resource. Discovery, fetch, and apply
must work for it with no code change.

Current conformance: see the [conformance report of 2026-12-18](conformance-2026-12-18.md)
