---
type: ADR
title: Idempotent apply, explicit delete
description: Apply is an idempotent upsert. Delete is a separate, explicit operation.
tags: [adr, apply, idempotence, manifest]
timestamp: 2026-12-18T00:00:00Z
---

# ADR 0002: Idempotent apply, explicit delete

- **Status**: accepted
- **Date**: 2026-12-18
- **Supersedes**: none
- **Superseded by**: none
- **Related**: [ADR 0003](0003-idempotent-export-import-round-trip.md)

## Context

The tool does declarative administration. A user applies the same
manifest many times, for example from a pipeline. The manifest gives
the necessary state, and the user does not know if an object is
already in Keycloak. A second apply that fails, or that makes a second
copy of an object, makes the manifest unsafe to use again.

## Decision

Applying CRUD is idempotent: apply is an upsert (create when absent,
update when present); delete is a separate, explicit operation.

This rule forbids:

- An apply that fails because the object is already there.
- An apply that makes a second copy of an object that is already
  there.
- An apply that deletes an object when the caller did not ask for the
  delete. An object that is not in the manifest is not a delete
  request.
- A second apply of the same manifest that changes the state of
  Keycloak.

## Consequences

- A user can apply a manifest again after a failure. No cleanup is
  necessary.
- Apply must find each object on the server before it writes. This
  needs a correct identity for each object type and adds read
  requests.
- Apply does not remove objects that are no longer in the manifest.
  The user must ask for each delete, for example with `delete: true`
  in the manifest.

## Compliance check

A test applies a manifest to an empty realm, and then applies the same
manifest again. The second apply must report zero creates and zero
failures. A fetch before and after the second apply must give the same
export.

A second test removes an object from the manifest and applies again.
The object must stay in Keycloak. The object must go only after an
explicit delete.

Current conformance: see the [conformance report of 2026-12-18](conformance-2026-12-18.md)
