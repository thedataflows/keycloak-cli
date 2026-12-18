---
type: ADR
title: Spec-driven dynamic API access
description: The library composes each request from the OpenAPI spec, for all Keycloak versions.
tags: [adr, openapi, kcapi]
timestamp: 2026-12-18T00:00:00Z
---

# ADR 0001: Spec-driven dynamic API access

- **Status**: accepted
- **Date**: 2026-12-18
- **Supersedes**: none
- **Superseded by**: none
- **Related**: [ADR 0004](0004-full-spec-object-coverage.md), [design: kcapi library](../design/kcapi-library.md)

## Context

The Keycloak Admin REST API changes between Keycloak versions. Each
version has its own OpenAPI spec, and the caller supplies the spec
(`--spec-path` or `kcapi.SpecSource`). The
[README](../../README.md#how-it-works) says that the tool derives each
resource type, operation path, request schema, and path parameter from
the spec. The [kcapi design](../design/kcapi-library.md) has the goal
to use all operations of a Keycloak instance that agrees with the
supplied spec, and to accept a new spec without a code change.

## Decision

The library dynamically composes and uses any combination of API
endpoint, with the verbs the spec defines, the filters (query
parameters) the spec defines and objects as payload, and returns what
the OpenAPI spec allows and defines, irrespective of the Keycloak
version.

This rule forbids:

- Hard-coded endpoint paths in the request path of the code.
- Hard-coded parameter names in the request path of the code. This
  includes path parameters and query parameters.
- A list of supported verbs, filters, or payload types that is smaller
  than the spec.
- A check of the Keycloak version that changes the behavior. The spec
  is the only source of the differences between versions.
- A request that the spec does not define.

## Consequences

- A new Keycloak version needs a new spec file, not a code change.
- The library is only as correct as the spec. If the spec is wrong or
  not complete, the library is wrong or not complete in the same way.
- The library returns JSON as the spec defines it. There are no typed
  Go models, so the caller decodes the response.
- Keycloak knowledge that the spec does not contain must not be in the
  request path. The only permitted location is the registry of
  [ADR 0005](0005-deduced-relationships-from-admin-guide.md).

## Compliance check

A test loads a spec and lists all (path, method) pairs. For each pair,
the test calls `kcapi.Invoke` against a fake server and makes sure that
the request has the path and the method of the spec. Each pair of the
spec must be reachable through `kcapi.Invoke`.

A second test uses a spec with a path, a query parameter, and a payload
that the bundled spec does not have. `kcapi.Invoke` must send them with
no code change. A search of the request path of the code must find no
literal endpoint path and no literal parameter name.

Current conformance: see the [conformance report of 2026-12-18](conformance-2026-12-18.md)
