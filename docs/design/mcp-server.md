---
type: Design
title: MCP server
description: Design of the keycloak-cli mcp command, an MCP server that gives the kcapi and manifest libraries to LLM agents as nine tools.
tags: [design, mcp, kcapi]
timestamp: 2026-12-21T00:00:00Z
---

# Spec: MCP server (`keycloak-cli mcp`)

Status: implemented. The command is `cmd/mcp.go`. The server is `pkg/mcpserver`.

## Goal

Expose `kcapi` and `manifest` operations as MCP tools over stdio or streamable HTTP.

## Entry point and configuration

- Subcommand `keycloak-cli mcp` (kong, package `cmd`), server in
  `pkg/mcpserver`.
- Transport: **stdio** (default) or **streamable HTTP** via
  `--transport=http`; `--http-addr` sets the listen address (default
  `127.0.0.1:8081`). The HTTP surface has no authentication. The command
  refuses an `--http-addr` that is not a loopback address unless
  `--allow-remote` is set. The loopback check plus the SDK's DNS-rebinding
  protection are the safety net; do not expose it without adding auth. stdio's stdout carries only protocol frames;
  all logging goes to stderr.
- Config reuses the existing globals: `--keycloak-base-url` (`-u`, env
  `KEYCLOAK_BASE_URL`, default `http://localhost:8080`), `--spec-path`
  (required, no default), `--timeout` (default `5s` per HTTP request,
  not per tool call). Credentials resolve from the
  environment at request time (kcapi's as-built flow); the server never takes
  a secret on its command line.
- The server shares a `kcapi.Client` and a `manifest.Service` built from the same spec.
- The HTTP transport runs the MCP **2026-07-28 stateless core**: no
  `initialize` handshake and no sessions on the wire — every POST declares its
  protocol version (header + per-request `_meta`) and any request can be
  served by any instance, so a plain round-robin load balancer works. GET and
  DELETE return `405` with `Allow: POST`. Old-protocol clients that still
  handshake are served through the SDK's compatibility path. The tool catalog
  is static, so list results advertise the cacheable ttl hint (5 min,
  scope `public`).
- On startup the command prints an operator quick guide to stderr: the tool
  list, the safety rule, and wiring snippets for Claude Code, generic
  `mcp.json` harnesses, and the HTTP transport (`mcpserver.Guide`).

## Tools

| Tool | Arguments | Maps to | Annotation hints |
|---|---|---|---|
| `kc_operations` | `resource?`, `method?`, `tag?`, `search?` | `Operations(OpFilter)` | read-only |
| `kc_invoke` | one of `resource`, `path`, `op`; `verb`, `realm?`, `params?` (k=v map), `body?` (JSON text), `contentType?`, `confirm?` (bool) | `InvokeResponse(Call)` | read-only=false, destructive |
| `kc_list` | one of `resource`, `path`, `op`; `verb` (GET only), `realm?`, `params?` | `ListAll(Call)` | read-only |
| `kc_resolve` | `type`, `name`, `realm?` (or `id`) | `Resolve(Ref)` | read-only |
| `kc_neighbors` | `type`, `name`, `realm?` (or `id`), `child?`, `parent?` | `Resolve(Ref)` + `Neighbors(node, EdgeFilter)` | read-only |
| `kc_edges` | — | `Edges()` | read-only |
| `kc_fetch` | `realm?`, `resources?`, `search?`, `max?`, `parent?`, `includeRelationships?`, `depth?`, `filter?`, `exactMatch?`, `fullRepresentation?` | `manifest.Service.Fetch(FetchQuery)` | read-only |
| `kc_apply` | `resources?` (kcapi.Resource shapes), `relationships?`, `options?` (`dryRun`, `delete`, `continueOnError`, `reconcile`), `confirm?` (bool, required) | `manifest.Service.Apply(...)` | read-only=false, destructive |
| `kc_reload` | — | `Reload(ctx)` + manifest service rebuild | safe, not read-only of Keycloak |

`kc_invoke` selects the operation in one of three modes: `resource` with `verb`,
`path` with `verb`, or `op`. `path` is the exact spec path template that
`kc_operations` reports (for example `/admin/realms/{realm}/groups/count`). It
reaches every operation of the spec. `contentType` selects one of the request
media types that the operation declares, when it declares more than one. For a
text media type, put a JSON string containing the text in `body`.

`kc_invoke` returns valid JSON as JSON when the media type is JSON or absent.
It returns other bodies as text, including whitespace, and an empty body as
`null`. Use `InvokeResponse` for binary data. If a body labelled JSON is
malformed or fails schema validation, the tool returns the body first and
then the error and HTTP status, with `isError: true`.

`kc_neighbors` walks the edge's **collection prefix**: for a parent it lists
child collections (e.g. an organization yields its `groups` collection), it
does not instantiate single-child item paths. Tool descriptions say so.

`kc_list` pages only when the operation declares both `first` and `max`;
otherwise it sends one request. A nonempty body must be a JSON array.

`kc_fetch` returns `resources`, `relationships` and `failures`. Check the
failures before using the data. Pass only the resource and relationship
arrays to `kc_apply`, not the complete response. Add `confirm: true` and
any `options`. Relationship `data` can be any JSON value at the tool
boundary. The manifest service validates it against the spec.

An explicit `delete: true` can remove a relationship without `reconcile`.
With `reconcile`, the service also removes unlisted relationships for the
same parent and kind in the desired set. It adds replacements first and
skips removals for that parent and kind if an addition fails.

## Safety model (as chosen)

Two rules:

- **`kc_list` is read-only by construction**: it refuses any operation whose
  verb is not a known GET, before anything is sent.
- **State-changing work requires an explicit `confirm: true` tool argument.**
  Only known GET and HEAD operations bypass confirmation in `kc_invoke`.
  All other verbs, including unknown verbs, require confirmation. `kc_apply` requires
  `confirm: true` on every call, dry-run included (locating existing resources
  already sends requests). No server-level read-only mode, no flags.

## Cancellation and reload

`kc_fetch` and `kc_apply` run one at a time, even across a reload. A queued
apply checks its context after it gets the lock. If the context has ended,
it starts no writes. Explicit caller cancellation during apply stops further
writes even with `continueOnError`. It does not undo requests already accepted by
Keycloak.

`kc_reload` builds a new client and manifest service before it replaces
the current pair. Custom builders must use an equivalent loaded spec.
`Spec.SameVersion` checks the OpenAPI bytes and effective override settings.
The specs can have different pointers or source paths. A failed reload
leaves both unchanged. Calls that already captured the old pair keep it,
including manifest calls waiting for the lock.

## Error mapping

Tool failures set `isError: true`. HTTP errors can include the operation,
status and a limited response body. Local validation errors have no HTTP
response.

- If `kc_list` returns items and a schema error, the items precede the error.
- `kc_fetch` keeps the partial report and sets `isError` for any failure
  other than `notFound`, including a relationship read failure.
- `kc_apply` keeps available `Results` and the `Failed` count. An apply
  error or a nonzero failure count sets `isError`, even with
  `continueOnError`. If apply returns both a report and an error, the
  error follows the report. An error before results exist can stand alone.

## Dependencies

Official SDK `github.com/modelcontextprotocol/go-sdk` v1.8.0, vendored.

## Acceptance scenarios (executable: `pkg/mcpserver`)

1. Server exposes the library surface: kc_invoke, kc_neighbors, kc_operations,
   kc_reload, kc_resolve, kc_list, kc_edges, kc_fetch, kc_apply.
2. `kc_operations` lists spec operations; `resource`/`method` filters narrow.
3. `kc_invoke` GET reaches the fake Keycloak and returns its JSON body.
4. `kc_invoke` POST without `confirm` is rejected client-side; the fake
   Keycloak records no request.
5. `kc_invoke` POST with `confirm: true` reaches the fake Keycloak.
6. `kc_resolve` resolves a realm by name through the real kcapi flow.
7. `kc_neighbors` walks a parent's child collection and returns edges.
8. `kc_reload` completes without error and rebuilds the manifest service.
9. kcapi failures surface as tool error results carrying kind and status.
10. `kc_resolve` resolves a realm by its own name onto
    `GET /admin/realms/{name}`; `kc_neighbors` from the realm node lists the
    realm-rooted child collections.
11. Stdio smoke: the built binary completes an MCP initialize handshake over
    stdin/stdout, lists the nine tools, and prints the quick guide to stderr
    while stdout stays protocol-clean.
12. Streamable HTTP speaks the 2026-07-28 stateless core: a raw POST of
    `tools/list` with the protocol-version header + `_meta` is answered
    without any initialize handshake and without a session id; GET and DELETE
    are refused with `405` + `Allow: POST`; an old-protocol client that still
    initializes is served unchanged. `tools/list` advertises
    `ttlMs: 300000` / `cacheScope: "public"`.
13. HTTP smoke: the built binary with `mcp --transport=http` opens the
    listener and serves the nine tools to a streamable-HTTP MCP client;
    ctx cancellation shuts the server down cleanly despite open client
    sessions.
14. `kc_list` walks a GET collection into one JSON array and refuses non-GET.
15. `kc_edges` lists the parent→child vocabulary (realms>users present).
16. `kc_fetch` returns `{resources, relationships, failures}` for a realm.
17. `kc_apply` without `confirm` sends nothing; with `confirm: true` it
    applies and returns the per-resource report.
18. `mcpserver.Guide` names every tool, the safety rule, the Claude Code and
    `mcp.json` wiring, and the HTTP endpoint with its loopback caveat.

## Out of scope

Resources/prompts/sampling, HTTP transport authentication, per-tool authn,
server-side read-only mode, operationId mode beyond passing `op` through (the
vendored spec has none), a compare tool (`manifest.Service.Compare` is not
exposed).
