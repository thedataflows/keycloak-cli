---
type: Design
title: kcapi library
description: Design of pkg/kcapi, the spec-driven Keycloak client library, with the differences between the design and the code.
tags: [design, kcapi, openapi]
timestamp: 2026-12-21T00:00:00Z
---

# Design: `pkg/kcapi` — spec-driven Keycloak client library, generic CLI, MCP server

## Current API

- The vendored `keycloak-oapi/${KEYCLOAK_VERSION}.spec.json` defines **no operationIds**, so resource+verb is
  the primary resolution mode everywhere (`Call{Resource, Verb}`, `invoke --resource --verb`,
  `graph` types). `Op` mode still works for specs that carry operationIds.
- `Call` has a third resolution mode: `Path` with `Verb` (`invoke --path --verb`). `Path` is the
  exact spec path template. It reaches every operation of the spec. Resource+verb selects the most
  specific path that the parameters can fill, so it cannot address some operations.
- `ValidateCall` checks a known path and method offline. It shares request validation and
  encoding with `Invoke`. Use declared path and query parameters only. Comma-separated
  array parameters become repeated keys. Empty values must match the declared type.
  JSON `null` differs from an omitted body. The schema controls nulls and `uniqueItems`.
- `Call.ContentType` selects a declared request media type. For text, supply a string;
  for a form, supply an object. `Accept` lists the declared response media types.
- `InvokeResponse` preserves successful response bytes, status and content type. Use it
  for text or downloads. `Invoke` expects JSON and returns nil for an empty body. Both
  can return data and an error: malformed JSON labelled as JSON gives `KindServer`;
  a schema mismatch gives `ErrValidation`. Check the error before decoding.
- `Neighbors` traversal instantiates each edge's **collection prefix** — the spec path ending
  directly before the child's placeholder (e.g. `/admin/realms/{realm}/users/{user-id}/groups`) —
  rather than the edge's own path, so the walk lists collections instead of having to guess child
  ids the parent cannot know.
- Manifest flows use the relationship registry in `kcapi` for kinds, path matching, parameter
  types and delete operations. The registry also holds field rules (`FieldRule`, roles `reference`,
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
- Path values are URL-escaped. An empty value, `.` or `..` fails before dispatch.
- `ListAll` uses one spec snapshot for all pages. It pages only if the operation declares
  both paging parameters (default `first` and `max`). An empty body ends the walk. A
  nonempty body must be an array, not `null`. Items can accompany a schema error.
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
- Write-only field rules preserve caller-defined keys in `attributes`, `clientRoles`
  and `applicationRoles`. They still remove secrets such as `config.clientSecret`.
- The MCP server is **implemented** (`cmd/mcp.go`, `pkg/mcpserver`). See
  [mcp-server.md](mcp-server.md). It has nine tools, also `kc_fetch` and `kc_apply`: the non-goal
  "No manifest apply exposed over MCP in v1" below does not hold. It has no server-level
  read-only mode: a state change needs `confirm: true`.
- The commands are in `cmd/` and the entry point is `main.go`. `internal/cli` and
  `cmd/keycloak-cli` in the architecture below do not exist.
- `compare` is a library function: `manifest.Service.Compare`. The `compare` command calls it.

## Requests and errors

- `New` and `Reload` fetch `SpecSource.URL` through the configured HTTP client. A download
  must return HTTP 200 and fit in 32 MiB. The default client uses `Config.Timeout`
  (30 seconds if unset). Set a timeout on a custom `Config.HTTP` client. Failed reloads
  leave the previous spec and runtime in use. `Client.Snapshot` pins a pair across calls.
- Admin API requests other than GET and HEAD do not follow redirects. Invoke and resource
  reads reject bodies over 10 MiB instead of parsing a truncated result. Resource and
  collection reads reject JSON `null`, trailing text and multiple JSON values.
- Inspect `*kcapi.Error` with `errors.As`. Non-2xx Admin API errors include the HTTP
  status and up to 4 KiB of body. For a 2xx response that fails validation, read the
  status from `InvokeResponse`’s returned `Response`. A token endpoint HTTP 400 is an
  authentication failure, not an Admin API validation error. Grant errors display the
  status without the response body.
- If the token endpoint returns a status other than HTTP 200, use `errors.As` on the
  error from `auth.New().ClientCredentialsToken` to find an
  `interface{ TokenEndpointStatus() int }`. The message shows the HTTP status.
  It includes only allowlisted OAuth error codes such as `invalid_client` from the
  response body.
- Without `Config.Auth`, `Config.Credentials` only validates the grant shape. The default
  service reads process tokens. The CLI loads environment files; `kcapi.New` does not.
  With `Config.Auth`, the client calls the supplied service’s `AccessToken` method.
- Each Admin API request, page, automatic refresh and password fallback has its own
  timeout. A positive `Config.Timeout` caps each request even with a custom HTTP client.
  A shorter client timeout still applies. Caller cancellation stops a renewal lock wait
  or exchange. See [Token lifetime](../../README.md#token-lifetime) for scope and reuse.
- With a positive `manifest.Config.Timeout`, `Fetch` and `Apply` ignore a caller deadline
  that already expired on entry. A live caller deadline can still cut requests short.
  Explicit caller cancellation stops further writes even with `ContinueOnError`.
  Check the returned error and `ApplyReport.Failed`. Earlier writes are not rolled back.

## Risks

- **Spec drift.** After a successful `Client.Reload`, `Invoke` validates new calls against
  the new spec. For a path and method that the spec no longer lists, `Invoke` returns
  `ErrValidation` without sending a request. A failed reload leaves the previous spec and
  runtime in use. In-flight calls and earlier snapshots keep their original pair. To check
  and send a call against one spec, take a `Client.Snapshot`. Pass its `Spec()` to
  `ValidateCall` and call `Invoke` on the same snapshot.
- **Graph inference.** Spec paths determine edge direction and cardinality. A collection
  prefix that supports only `DELETE`, such as the login-failure reset for all users,
  does not establish a relationship. `CascadeOwner` is a hint, not a deletion policy.
  It is true when the spec has no standalone
  `DELETE /<child>/{id}` relative to the realm path. Inspect edges with `kc_edges` and
  operations with `kc_operations`. The `edgeNames` overrides change only the display names
  in `Edges` and on the edges that `Neighbors` walks. They cannot change direction.
  Manifest relationships that the spec does not describe still use the `kcapi` registry
  under [ADR 0005](../adr/0005-deduced-relationships-from-admin-guide.md).
- **Migration regressions.** `90a0092` moved `pkg/catalog` into `pkg/kcapi`. `5fe9b42`
  moved the runtime client there. `765ae70` moved the remaining `pkg/admin` flows into
  `pkg/manifest`. Go skipped the five `TestMinimalSpec*` tests under `internal/testdata`.
  They now run in `pkg/kcapi`. Run `mise run ci:test unit` to check for regressions.

## Original design (historical)

The remaining sections describe the original proposal, not the current API. For working
examples, see [Library usage](../../README.md#library-usage-pkgkcapi).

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
