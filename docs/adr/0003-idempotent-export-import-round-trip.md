---
type: ADR
title: Idempotent export and import
description: An export that is imported again gives the same state, for all objects in all combinations.
tags: [adr, fetch, apply, idempotence, round-trip]
timestamp: 2026-12-19T00:00:00Z
---

# ADR 0003: Idempotent export and import

- **Status**: accepted
- **Date**: 2026-12-18
- **Supersedes**: none
- **Superseded by**: none
- **Related**: [ADR 0002](0002-idempotent-apply-explicit-delete.md), [ADR 0004](0004-full-spec-object-coverage.md)

## Context

Users fetch the state of a Keycloak instance and apply it again: to
the same instance, or to a different instance as a copy. The
[README](../../README.md#how-it-works) says that fetch removes the
fields that the server manages, so that the manifest is applicable
again. If an export loses data, or if apply rejects an export, the
export is not a safe copy. Issues 0010 and 0011 were defects of this
type.

## Decision

Exporting, then importing the export of any object in any combination
is idempotent.

The rule applies to each object type, to relationships, and to each
subset of objects that a user can fetch.

This rule forbids:

- An export that apply rejects.
- An export that loses data that apply can write. Fetch removes only
  the fields that the server manages.
- An import of an export that changes the state of the server that the
  export came from.
- A round trip that is correct only for a fixed list of object types,
  or only when the user fetches all objects together.

## Consequences

- An export is a safe backup and a safe source for a copy.
- The list of fields that the server manages must be correct for each
  object type. A missing entry breaks the import. An entry that is not
  necessary loses data.
- Some data is write-only or read-only in Keycloak, for example
  secrets and credentials. Each such field needs a rule, and the rule
  must be visible to the user.
- The test must cover all object types of the spec, which makes the
  test large and slow.

## Compliance check

A test does fetch, then apply of the export, then fetch again. The two
exports must be equal. The apply must report zero creates and zero
failures on the server that the export came from.

The test does this for each object type of the spec and for mixed
subsets of object types. It also applies the export to an empty
server, and a fetch from that server must give an equal export.

Current conformance: see the [conformance report of 2026-12-19](conformance-2026-12-19.md)
