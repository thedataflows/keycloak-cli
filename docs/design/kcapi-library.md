---
type: Design
title: kcapi library
description: Design of pkg/kcapi, the spec-driven Keycloak client library, with the differences between the design and the code.
tags: [design, kcapi, openapi]
timestamp: 2026-12-19T00:00:00Z
---

# Design: `pkg/kcapi` — spec-driven Keycloak client library, generic CLI, MCP server

Status: **shipped.** The design below was implemented on `feat/kcapi-library` (plan:
`docs/superpowers/plans/2026-09-22-kcapi-library.md`); the body remains as originally written for
historical context. Deviations from the design as actually built (checked against the code on
2026-12-19):

- The vendored `keycloak-oapi/${KEYCLOAK_VERSION}.spec.json` defines **no operationIds**, so resource+verb is
  the primary resolution mode everywhere (`Call{Resource, Verb}`, `invoke --resource --verb`,
  `graph` types). `Op` mode still works for specs that carry operationIds.
- `Call` has a third resolution mode: `Path` with `Verb` (`invoke --path --verb`). `Path` is the
  exact spec path template. It reaches every operation of the spec. Resource+verb selects the most
  specific path that the parameters can fill, so it cannot address some operations.
- `Invoke` rejects a parameter that is not a path placeholder or a declared query parameter of the
  operation. A query parameter with an array schema takes a comma-separated value.
- `Call.ContentType` selects the request media type when the operation declares more than one.
  A text media type takes a string body. The `Accept` header lists the response media types that
  the operation declares.
- `Invoke` returns JSON only. `InvokeResponse` returns `Response{Status, ContentType, Body}` for an
  operation that returns text, YAML or a download. A JSON response that does not agree with the
  response schema of the spec is returned together with an `ErrValidation` error.
- `Neighbors` traversal instantiates each edge's **collection prefix** — the spec path ending
  directly before the child's placeholder (e.g. `/admin/realms/{realm}/users/{user-id}/groups`) —
  rather than the edge's own path, so the walk lists collections instead of having to guess child
  ids the parent cannot know.
- The legacy curated relationship registry was **retained in full** inside `kcapi`
  (`relationship_registry.go`: kinds, path matching, param types, delete-operation building), not
  reduced to display-name-only overrides; it still powers the manifest relationship flows pending
  a successor design. The registry also holds field rules (`FieldRule`, roles `reference`,
  `deferred`, `owned-parent`, `owner`, `parent-address`, `id-alias`, `unordered`, `not-portable`,
  `full-representation`, `omit-on-create`, `merged`, `server-default`), the names of the paging
  and filter query parameters, and the path preferences. The keys `fieldRules`, `queryParams`
  and `pathPreferences` of `relationship-overrides.yaml` change them.
- Each `Spec` builds its own registry and field tables at construction. `NewSpec` reads
  `relationship-overrides.yaml`, `field-overrides.yaml` and `built-in-resources.yaml` of the
  directory of the spec. `NewSpecFromBytes` uses the built-in values. A later load does not
  change the tables of an earlier `Spec`. The package-level `Install*` functions and the
  `Apply*` functions that changed process-wide tables are deleted. The `Spec` methods read them: `Spec.Registry`, `Spec.FieldReferences`,
  `Spec.UnorderedFields`, `Spec.MergedFields`, `Spec.IsBuiltIn`, `Spec.DoNotCreate`,
  `Spec.IdentifierOf`, `Spec.NameOf` and the others.
- No function uses the spec of the last load. `kcapi.DefaultSpec` and `kcapi.DefaultRegistry`
  are deleted. `manifest.NormalizeForApply`, `manifest.NormalizeRoundTrip`,
  `manifest.CompareRoundTrip`, `manifest.LoadPaths` and `manifest.ParseRelationshipManifest`
  take a `*kcapi.Spec` as the first argument. `manifest.Config.Spec` gives a service a spec that
  is already loaded. A `Spec` from bytes or from a URL has no override directory: it has its own
  default tables (`TestSpecFromBytes_HasItsOwnDefaultTables`).
- `Resource.Identifier`, `Resource.Name` and `Resource.DisplayName` are deleted. Use
  `spec.IdentifierOf`, `spec.NameOf` and `spec.DisplayNameOf`.
- `output.WriteResourceTable`, `output.WriteResourcesToDir` and `output.WriteComparisonReport`
  take a `*kcapi.Spec`.
- A nil `Spec` gives an error in `LoadPaths` and `ParseRelationshipManifest`, and a panic with
  a clear message in `NormalizeForApply`, `NormalizeRoundTrip`, `CompareRoundTrip` and
  `NormalizeExport`.
- `Spec.RootType` returns the type that the realm placeholder of the spec addresses. The code
  does not assume the name `realm`.
- The admin prefix comes from the spec: `Spec.RealmPath` is the leading part that most
  operations share, and `Spec.RealmCollectionPath` is that path without the placeholder. The
  registry removes this prefix from relationship paths. Outside the registry files, `pkg/kcapi`
  and `pkg/manifest` have no literal `/admin/realms`
  (`TestConformance_NoAdminPrefixOrPagingLiteralOutsideRegistry`).
- `Config.Credentials` **validates the intended grant shape only** (password pair vs client
  secret, mutual exclusivity); the actual token values are resolved from the environment
  (`KEYCLOAK_ACCESS_TOKEN`/`KEYCLOAK_REFRESH_TOKEN`) exactly as the CLI's `.env` flow does.
  Programmatic token sourcing goes through `Config.Auth` (`auth.Service`;
  kcapi only calls its `AccessToken` method).
- `ListAll` pages only when the operation declares both `first` and `max`. Otherwise it sends
  one request. A body that is not a JSON array is an error.
- A response larger than 10 MiB is an error.
- Path values are URL-escaped. A path value that is empty, `.` or `..` is an error, and no
  request is sent.
- Relationship kinds match spec paths on the literal segments, so a spec that gives the path
  parameters different names still works. `client-role-composite` is discovered.
  `{name: X, disabled: true}` in `relationship-overrides.yaml` fully disables a kind.
- DELETE resolves for `clientscope`, `identityprovider`, `authenticationflow` and `realm`.
- The identifier of a group and of an organization is its `id`. The `{org-id}` path value is
  the id, not the alias. `Resolve` works for `roles` and `client-scopes`.
- Canonical export and comparison ignore volatile fields at every depth except inside
  `attributes`, `config`, `clientRoles` and `applicationRoles`. These maps have arbitrary keys.
  For a user, the raw response retains `userProfileMetadata` when the server returns it.
  The canonical export omits that field but retains a role mapping with that client ID.
  `addVolatile` and `removeVolatile` in `field-overrides.yaml` change the set of volatile
  fields per type. The keys `identifiers`, `display`, `sortKeys` and `nameFields` of
  that file replace the identifier fields, the display field and the list sort fields.
- Token refresh uses `KEYCLOAK_REALM` (default `master`). `.env` is written with mode `0600`.
  Tokens and passwords are not written to the debug log.
- The MCP server is **implemented** (`cmd/mcp.go`, `pkg/mcpserver`). See
  [mcp-server.md](mcp-server.md). It has nine tools, also `kc_fetch` and `kc_apply`: the non-goal
  "No manifest apply exposed over MCP in v1" below does not hold. It has no server-level
  read-only mode: a state change needs `confirm: true`.
- The commands are in `cmd/` and the entry point is `main.go`. `internal/cli` and
  `cmd/keycloak-cli` in the architecture below do not exist.
- `compare` is a library function: `manifest.Service.Compare`. The `compare` command calls it.
- `Config.HTTP` (kcapi and manifest) replaces the HTTP client for the Keycloak requests.

## Context

Today the repo is a CLI whose intelligence lives in `pkg/admin` (runtime client, apply/fetch flows)
and `pkg/catalog` (contracts, identity resolution, relationship patterns). A full Keycloak OpenAPI
spec ships at `keycloak-oapi/${KEYCLOAK_VERSION}.spec.json` and is updated over time. The ponytail audit found
dead code (`pkg/models/models.gen.go`, `cmd/gen-rel-schema` + `generated/relationships.json`
schema output) and duplicated logic inside `pkg/catalog` and `pkg/admin`.

Goal: a first-class Go library that can drive **any** Keycloak instance matching the given spec —
every operation, not just manifest-supported types — plus the relationships between Keycloak
objects, a CLI exposing both, and (designed, then built) an MCP server so LLMs can work with
Keycloak instances through a lightweight tool surface.

## Goals

- `pkg/kcapi`: spec-loaded generic client. All operations discovered from the spec, invocable by
  `operationId` or resource+verb, validated against the live catalog.
- Relationships as data: edges inferred structurally from path templates; public graph queries
  (`Resolve`, `Neighbors`).
- Tolerates spec updates without code changes; supports atomic reload.
- CLI keeps current behavior (migrated onto `kcapi`), gains `invoke` and `graph` commands.
- MCP server design included; implementation is the final phase.
- Phase 0 applies the audit fixes as part of the migration.

## Non-goals

- No generated typed models (the audit deletes `pkg/models/models.gen.go`; it stays deleted).
- No manifest apply exposed over MCP in v1.
- No offline mock server product; tests use `httptest` fakes only.

## Architecture (end state)

```
pkg/kcapi        library: spec-driven client, generic invoke, catalog, graph
pkg/manifest     declarative fetch/upload/compare, rebuilt on kcapi (RealmCache lives here)
pkg/auth         unchanged (token sources); kcapi consumes it
internal/cli     commands migrate to kcapi + manifest; new `invoke` and `graph` commands
cmd/keycloak-cli unchanged entry point
```

`pkg/admin` dissolves: runtime client, identity resolution, and relationship fetching move into
`kcapi`; manifest flows move to `pkg/manifest`. `pkg/realmgen` and `pkg/output` are unaffected.

Deleted in phase 0: `pkg/models/`, `cmd/gen-rel-schema/`, `generated/relationships.json`
(no external consumer was flagged; the schema it produced is replaced by catalog validation).

## kcapi public API

```go
client, err := kcapi.New(kcapi.Config{
    BaseURL: "https://kc.example.com",
    Spec:    kcapi.SpecSource{Path: "keycloak-oapi/${KEYCLOAK_VERSION}.spec.json"}, // Path, URL, or Raw bytes
    Auth:    kcapi.Credentials{ClientID: "...", ClientSecret: "..."}, // client-credentials or password grant
})

// Discovery — reflects the loaded spec.
ops, err := client.Operations(kcapi.OpFilter{Resource: "users", Method: kcapi.Get})

// Generic invoke.
out, err := client.Invoke(ctx, kcapi.Call{
    Op:     "getUser",              // operationId; or kcapi.ByVerb("users", kcapi.Get)
    Realm:  "demo",
    Params: kcapi.P{"id": "…"},     // path + query params, validated against the spec
    Body:   bodyJSON,               // optional; any JSON-serializable value
})

// Relationships & graph.
node,  err := client.Resolve(ctx, kcapi.Ref{Type: kcapi.User, Name: "alice", Realm: "demo"})
edges, err := client.Neighbors(ctx, node, kcapi.EdgeFilter{Child: kcapi.Role})
```

### Catalog

Moved from `pkg/catalog`, generalized. Every path+method becomes an `Operation{id, resource, verb,
pathTemplate, params, requestSchema, responseSchema, tags}`. `Operations()` enumerates all of them;
nothing is restricted to manifest-supported types. Resource names derive from path segments
(`{realm}/users/{id}` → resource `users`), with a small override table for odd cases.

### Relationships

Inferred structurally: any path template containing a parent-collection placeholder plus child
identifiers yields an edge `{ParentType, ChildType, PathPattern, Cardinality, CascadeOwner}`.
The existing curated registry (`catalog/relationship_registry.go`) drops to optional display-name
overrides only. Edges power `Neighbors`, which instantiates child patterns from a resolved parent
resource (reusing the proven pattern-instantiation and search-or-list identity resolution code,
now public).

### Spec updates

`client.Reload(ctx)` re-fetches the spec and swaps the catalog atomically (single pointer swap;
in-flight calls finish against the old catalog). Calls are validated against the live catalog, so
an updated spec takes effect without process restart. Additive spec changes require no code.

### Errors

`*kcapi.Error{Kind, Op, Status, Body}` with sentinels `ErrNotFound`, `ErrConflict`,
`ErrValidation`, `ErrAuth`. Kinds map from the existing contract error classification in
`pkg/catalog`/`pkg/admin/errors.go`. `errors.Is` works against both sentinels and wrapped errors.

### Responses

`Invoke` returns `json.RawMessage`; callers decode into their own types. A pagination helper
wraps Keycloak's `first`/`max` list parameters.

## CLI

- Existing commands (`fetch`, `upload`/`apply`, `compare`, `generate`, `admin-token`) keep exact
  behavior; their implementations migrate to `kcapi` + `manifest`.
- New: `keycloak-cli invoke <operation-id> --realm R [--param k=v ...] [--body @file]`.
- New: `keycloak-cli graph resolve|neighbors <type> <name> --realm R [--edge-type T]`.
- Both print JSON via the existing `pkg/output`.

## MCP server design

- Go, official `modelcontextprotocol/go-sdk`, stdio transport first.
- Tools: `kc_operations` (list/filter — LLM discovery), `kc_invoke` (generic call),
  `kc_resolve`, `kc_neighbors`. Manifest apply deliberately not exposed in v1.
- Safety: server-level read-only mode (HTTP method allowlist), tool annotations
  (`readOnlyHint`, `destructiveHint`), and destructive `kc_invoke` calls require an explicit
  `confirm: true` argument or they are rejected.
- Configuration via env/flags: base URL, client credentials, spec path, read-only flag.
- The server is a thin adapter: every tool maps onto one `kcapi` call; no business logic.

## Testing strategy

- Table-driven unit tests with `httptest` fake Keycloak per `kcapi` concern: invoke param
  validation, body handling, pattern instantiation, edge inference, reload atomicity, error
  mapping.
- Existing `pkg/admin` tests migrate with their code into `kcapi`/`manifest`.
- Integration tests against a live instance stay env-gated, skipped by default. As built: the
  only way to run the tests is `mise run ci:test [unit] [e2e]`, in a container with a memory
  limit. `e2e` runs the `TestLive_*` tests against a new Keycloak server. See the README.
- TDD throughout per repo conventions (acceptance tests first for each plan task).

## Risks

- Spec drift: guarded by catalog-driven validation (unknown ops fail loudly) and reload.
- Relationship inference noise: curated overrides table bounds display naming; edge direction is
  structural, so wrong inferences are visible in `kc_operations`/tests and fixable in one table.
- Migration regression risk: behavior-preservation is enforced by migrating existing tests
  unchanged where possible before refactoring their subjects.
