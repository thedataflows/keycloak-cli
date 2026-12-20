# Architecture Decision Records

ADRs record the *why* behind architectural decisions. Issues in
[`docs/issues/`](../issues/index.md) track the *what*: features, bugs,
tasks, and chores. When the README and an ADR disagree, the ADR wins.

## Accepted

* [ADR 0001](0001-spec-driven-dynamic-api-access.md) - The library composes each request from the OpenAPI spec, for all Keycloak versions.
* [ADR 0002](0002-idempotent-apply-explicit-delete.md) - Apply is an idempotent upsert. Delete is a separate, explicit operation.
* [ADR 0003](0003-idempotent-export-import-round-trip.md) - An export that is imported again gives the same state, for all objects in all combinations.
* [ADR 0004](0004-full-spec-object-coverage.md) - The library covers all Keycloak objects that the OpenAPI spec defines, dynamically.
* [ADR 0005](0005-deduced-relationships-from-admin-guide.md) - The library deduces the object relationships that the spec does not model, from the administration guide.

## Proposed

*No proposed ADRs.*

## Superseded

*No superseded ADRs.*

## Conventions

* [ADR Conventions](adr-conventions.md) - Numbering, front matter, header fields, body sections, and lifecycle rules
* [ADR Template](TEMPLATE.md) - Copy-and-fill template for new ADRs

## Conformance

* [Follow-up report 2026-12-20](followups-2026-12-20.md) - Two live versions, collection errors, audit observations and mixed resource triples.
* [Conformance report 2026-12-20](conformance-2026-12-20.md) - Checks for ADRs 0001–0005, the two offline specs and the live server.
* [Conformance report 2026-12-19](conformance-2026-12-19.md) - Previous checks and known gaps.
* [Conformance report 2026-12-18](conformance-2026-12-18.md) - Replaced. Measured conformance of commit 2b87202 with ADR 0001 to 0005, with the open gaps
