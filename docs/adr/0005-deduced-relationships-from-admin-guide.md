---
type: ADR
title: Relationships deduced from the administration guide
description: The library deduces the object relationships that the spec does not model, from the administration guide.
tags: [adr, relationships, registry, keycloak-admin-guide]
timestamp: 2026-12-18T00:00:00Z
---

# ADR 0005: Relationships deduced from the administration guide

- **Status**: accepted
- **Date**: 2026-12-18
- **Supersedes**: none
- **Superseded by**: none
- **Related**: [ADR 0001](0001-spec-driven-dynamic-api-access.md), [ADR 0004](0004-full-spec-object-coverage.md), [administration guide](../keycloak-admin.md)

## Context

The OpenAPI spec gives paths and schemas. It does not give all
relationships between objects. Some relationships are only a field
that holds the name or the id of an other object, and some are only in
the text of the administration guide. The
[README](../../README.md#how-it-works) says that the relationship
kinds, the identity field hints, and the built-in names are a table of
Keycloak knowledge in the code. The
[kcapi design](../design/kcapi-library.md) says that this registry
stays in `kcapi` in full.

## Decision

Where needed, object relationships that the OpenAPI spec does not
model are deduced and implemented in the library according to the
administration guide [`docs/keycloak-admin.md`](../keycloak-admin.md).

The relationship registry in `pkg/kcapi` is the one permitted location
for tables of Keycloak knowledge. The library matches each entry
against the supplied spec. The user can change or disable each entry
with an override file (`relationship-overrides.yaml`,
`field-overrides.yaml`).

This rule forbids:

- Tables of Keycloak knowledge in other locations, for example in the
  request path, in `pkg/manifest`, or in the CLI.
- A registry entry that the library uses when the supplied spec has no
  path or field that agrees with it.
- A registry entry that the user cannot override or disable.
- A registry entry for a relationship that the library can read from
  the spec.
- A relationship that is not in the spec and not in the administration
  guide.

## Consequences

- Export and import can include the relationships that the spec does
  not show. [ADR 0003](0003-idempotent-export-import-round-trip.md)
  needs this.
- The registry is code that people maintain. When Keycloak adds a
  relationship, a person must read the guide and add an entry.
- The guide is text for administrators, not a formal model. To deduce
  a relationship from it is a judgment, and the judgment can be wrong.
- The match against the spec keeps the registry safe with other
  Keycloak versions. An entry that does not match is not used, and
  that relationship is then not covered for that version.

## Compliance check

A test has a list of the relationships that the administration guide
gives. Each relationship in the guide must have a registry kind or a
field reference rule. Each registry entry must match a path or a field
of the bundled spec.

A second test disables and changes entries through the override files
and makes sure that the library obeys. A search of the code must find
no table of Keycloak knowledge outside the registry.

Current conformance: see the [conformance report of 2026-12-18](conformance-2026-12-18.md)
