---
type: Reference
title: ADR conformance report 2026-12-18
description: Measured conformance of commit 2b87202 with ADR 0001 to 0005, with the open gaps.
tags: [adr, conformance, report]
timestamp: 2026-12-18T00:00:00Z
---

# ADR conformance report 2026-12-18

Checked commit: `2b87202`. Spec: `keycloak-oapi/26.7.4.spec.json` (273 paths,
413 operations). Live server: Keycloak 26.7.1, read requests only. All create,
update and delete evidence comes from `httptest` servers. The checks were
throwaway tests; they are not in the repository.

| ADR | Verdict |
| --- | --- |
| [0001](0001-spec-driven-dynamic-api-access.md) | Partly met |
| [0002](0002-idempotent-apply-explicit-delete.md) | Partly met |
| [0003](0003-idempotent-export-import-round-trip.md) | Not met |
| [0004](0004-full-spec-object-coverage.md) | Partly met |
| [0005](0005-deduced-relationships-from-admin-guide.md) | Partly met |

## ADR 0001: dynamic API access

Measured:

- `Client.Invoke` reaches 386 of 413 operations with the correct method and path.
- With all path parameters renamed, `Invoke` still reaches 386 of 413.
- An invented resource (`widgets`) works with `Invoke`, `ListAll`, fetch and apply, with no code change.

Gaps:

1. 25 operations cannot be addressed. A shorter path with the same last segment and verb wins (for example `GET /groups/count` goes to `/users/count`). `Call{Op}` reaches 0 operations, because the spec has no `operationId`.
2. 2 workflow operations are rejected: the spec gives a path parameter the type `object`.
3. Array query parameters cannot be sent (3 parameters on `GET /events` and `GET /admin-events`).
4. `Invoke` sends query parameters that the spec does not declare.
5. Bodies that are not JSON cannot be sent (4 operations; YAML and XML variants on 3 more).
6. `Invoke` does not check the response against the spec.
7. With renamed path parameters: name resolution fails for users, clients and roles, 23 of 245 edges are lost, and relationship fetch returns nothing.
8. With `{realm}` renamed, the full manifest layer fails.

## ADR 0002: idempotent apply

Measured on a stateful fake server: 13 resource types are created in run 1 and
updated in run 2, with no failure. Dry run sends no write request.

Gaps:

1. A component without `id` is created again on each apply.
2. An identity provider mapper with an `id` from another server is created again on each apply.
3. The id of a new client role is not mapped, so client role mappings fail in the first run.
4. Delete reports `not-found` for an object that exists, when the manifest has no `id` or a foreign `id`.
5. Delete of a manifest that contains a protocol mapper stops in validation.
6. A nested group with the parent given by name fails.
7. A failed result with status 0 is not counted as a failure.

## ADR 0003: export and import round trip

Measured on the live server, 5 realms: two exports of the same realm are equal.
`compare` of an export with its own realm never matches (exit 1 on all 5).

Gaps:

1. The canonical export writes names in relationship paths (95 to 100 percent of the paths). Apply sends them unchanged, and the server answers 404 to such paths.
2. The raw export cannot be applied: the apply order has a cycle between client and protocol mapper.
3. `compare` filters built-in objects on one side only, cannot fetch nested types at realm level, and a second normalization drops the `client` field.
4. Component identity is lost on export.
5. The identity provider `clientSecret` is dropped on export, and the update sends the configuration without it.
6. Nested server ids stay in the export (`clientUuid`, `parentId`, `clientScopeId`), so it works on the same server only.

## ADR 0004: full object coverage

Measured: 111 resource types on the bundled spec. 264 of 413 operations have a
manifest path through a resource contract; 116 have none.

Gaps:

1. Only 11 types have full top-level create, read, update and delete in the manifest layer.
2. `fetch <type>` fails for 32 nested types, because `--parent` works for executions only.
3. `fetch` fails for 9 types whose collection GET returns one object or an array of strings.
4. Manifest GET requests send no `Accept` header, so `fetch workflow` fails on a YAML answer.
5. 44 array collections can be fetched through no manifest path. They are reachable with `Invoke`.

## ADR 0005: deduced relationships

Measured: the registry has 21 relationship kinds, and all 21 match a path of the
bundled spec. On a live realm, 14 kinds return the same counts as direct requests.

Gaps:

1. 4 kinds return no data: `client-role-composite` (27 edges lost), `client-client-scope-mapping` (2), and the two organization group kinds without `--depth`.
2. Organization group role mappings and service account role mappings are not handled.
3. References by name give no apply order: an identity provider before its login flow, a service account user before its client.
4. There is no order inside one type: a component mapper before its provider, a child group before its parent.
5. A reference to an object that is not in the manifest is sent with the source id, with no warning.
6. `realm.firstBrokerLoginFlow` is not in the list of deferred realm fields.
7. No test holds the list of relationships from `docs/keycloak-admin.md`.

## Not checked

- No write request was sent to the live server.
- Only one real spec version was used. The other specs were altered copies of 26.7.4.
- Authorization services objects, workflows and client policies were not applied.
