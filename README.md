---
type: Guide
title: keycloak-cli
description: Use the CLI, MCP server and Go library to manage Keycloak through its OpenAPI spec.
tags: [keycloak, cli, kcapi, mcp]
timestamp: 2026-12-21T00:00:00Z
---

# keycloak-cli

A Go CLI for declarative Keycloak administration. It discovers Admin REST API operations from the supplied OpenAPI spec.

The tool loads manifest files (JSON or YAML), validates them against the Keycloak OpenAPI spec (passed with the required `--spec-path` flag; a bundled copy lives at `keycloak-oapi/${KEYCLOAK_VERSION}.spec.json`), and applies them via the Admin REST API. It can also fetch live state, compare it with local manifests, generate test fixtures, and manage admin tokens.

## How it works

1. **OpenAPI contract** — Commands that use the Keycloak Admin REST API load the spec from `--spec-path`.
2. **Resource mapping** — The CLI discovers CRUD operations per resource type (`realm`, `user`, `client`, `group`, `role`, etc.) by scanning the spec. It builds an internal routing table so `POST /admin/realms/{realm}/users` is used for creating users, `PUT /admin/realms/{realm}/users/{user-id}` for updates, and so on.
3. **Validation** — `upload` checks manifest schemas and operation contracts before apply. Some checks need live lookups.
4. **Dependency ordering** — `upload` orders resources by dependency, with parents before children.
5. **Relationship extraction** — The CLI can fetch and export relationships (user-group memberships, role composites, client scopes, etc.) by walking the live API state.
6. **Round-trip comparison** — The `compare` command canonicalizes both local manifests and fetched state (stripping server-managed fields) and performs subset-based comparison.

Not all knowledge comes from the spec. The relationship kinds, the field rules, the identity field hints and the built-in names are a table of Keycloak knowledge in the code. The CLI matches this table against the spec, and you can change it with the override files (`relationship-overrides.yaml`, `field-overrides.yaml`, `built-in-resources.yaml`).

## Features

- **Spec-aware validation** — Resources and relationships are validated against the Keycloak OpenAPI spec before apply.
- **Dynamic resource discovery** — The CLI discovers resource types with recognizable operations in the supplied spec.
- **Relationship validation** — Relationship operations are matched against the admin API contract using path template inference.
- **Fetch with relationship export** — Pull live state including user-group memberships, role composites, client scope mappings, federated identities, and organization links.
- **Canonicalized fetch** — Strip server-managed fields to produce a clean manifest suitable for re-apply.
- **Manifest generation** — Generate test realms with configurable counts of users, clients, roles, groups, organizations, identity providers, client scopes, authentication flows, password policies, and security defenses.
- **Round-trip comparison** — Compare local manifests with live Keycloak state through normalized resource and relationship state.
- **Dry-run uploads** — Validate and preview changes without writing to Keycloak.
- **Continue-on-error** — Apply as many resources as possible even when individual items fail.
- **Admin token retrieval** — Password-grant flow with automatic `.env` storage.
- **Tests in a container** — the task `mise run ci:test` runs the unit tests and the live tests through Dagger in a container with a memory limit.

## Build

```bash
go build .
```

This produces a `keycloak-cli` binary in the current directory. Once built (or installed on your `PATH`), use it directly:

```bash
keycloak-cli --help
```

## Commands

### Global flags

Every command accepts the same global flags:

| Flag                  | Short | Default                          | Description                               |
| --------------------- | ----- | -------------------------------- | ----------------------------------------- |
| `--keycloak-base-url` | `-u`  | `http://localhost:8080`          | Keycloak base URL                         |
| `--timeout`           | `-t`  | `5s`                             | Timeout for each request                  |
| `--spec-path`         |       | *(required except for help and `version`)* | Path to the OpenAPI spec |
| `--log-level`         |       | `info`                           | `trace`, `debug`, `info`, `warn`, `error` |
| `--log-format`        |       | `console`                        | `console` or `json`                       |

`--timeout` applies to each HTTP request, including each page, token refresh and password fallback. It does not limit the full command. Positive values below one second are valid. Zero or negative values use `5s`. The examples below assume `SPEC_PATH` is set or you supply `--spec-path`.

### Output files

`fetch`, `generate`, `upload` and `compare` write and close each output file in a private staging directory before they publish it. The destination must support hard links. For a single file, create its parent directory first. New files are owner-only (`0600`). To replace a regular file, use `--force` (`--overwrite` for `generate`). A file target cannot be a symbolic link, directory or device.

Replacement permissions differ. `fetch`, `upload` and `compare` keep the previous permission bits of a replaced file. `generate` keeps its output private: a replaced file becomes `0600`.

The CLI publishes one set of files at a time within a process. Without the overwrite flag, it stops if another writer creates a target file first.

Multi-file output is not atomic. If publication fails, the CLI tries to restore earlier files. It skips a target if it detects that another writer replaced it. If rollback fails, the error names the retained staging directory. Check the output after an error or interruption.

### `fetch`

Fetch resources from Keycloak.

```bash
# Fetch default resources (realm, user, client, group, role)
keycloak-cli fetch

# Fetch specific resource types
keycloak-cli fetch user,group,role --realm demo

# Fetch with relationships
keycloak-cli fetch user --realm demo --relationships -f json

# Canonicalize output for re-apply
keycloak-cli fetch --canonicalize -f json -o demo-manifest.json --realm demo

# Search and limit results
keycloak-cli fetch user --realm demo --search alice --max 10

# Filter fetched resources by exact name or id (case-insensitive)
keycloak-cli fetch client --realm demo myapp

# Output each resource to a separate file in a directory (requires structured format)
keycloak-cli fetch user --realm demo -f yaml -o ./out/

# Fetch a nested resource type through one parent, by name or id
keycloak-cli fetch authenticationexecution --realm demo --parent "browser"
keycloak-cli fetch protocolmapper --realm demo --parent my-app

# Fetch a nested resource type through all its parents
keycloak-cli fetch protocolmapper --realm demo

# Fetch up to N levels of child resources
keycloak-cli fetch client --realm demo --depth 2
```

Flags:
| Flag               | Short | Default                        | Description                                                       |
| ------------------ | ----- | ------------------------------ | ----------------------------------------------------------------- |
| `--realm`          | `-r`  |                                | Scope fetch to one realm                                          |
| `resources`        | (arg) | `realm,user,client,group,role` | Comma-separated resource types                                    |
| `filter`           | (arg) |                                | Filter fetched resources by exact name or id (case-insensitive)   |
| `--search`         | `-s`  |                                | Search filter for collection endpoints                            |
| `--max`            |       | `0`                            | Maximum results to return (`0` returns all items)                 |
| `--depth`          |       | `1`                            | Fetch child resources up to N levels deep                         |
| `--parent`         | `-p`  |                                | Parent of a nested resource type, by name or id. Default: all parents |
| `--relationships`  |       | `false`                        | Fetch supported relationship state                                |
| `--full-representation` |  | `false`                        | Request the complete representation on collection fetches (`briefRepresentation=false`), so attributes are returned for users, groups and organizations |
| `--canonicalize`   |       | `false`                        | Strip server-managed fields for re-apply                          |
| `--format`         | `-f`  | `table`                        | `table`, `json`, `yaml`, `toml`                                   |
| `--output`         | `-o`  |                                | Write output to a file or directory (ends with `/` for directory) |
| `--force`          |       | `false`                        | Overwrite the output file, or the files of a directory export that have the same name |
| `--exclude-fields` | `-e`  | `containerId`                  | Comma-separated fields to exclude                                 |
| `--long`           | `-l`  | `false`                        | Show detailed information                                         |

For operations that declare both paging parameters, `fetch` requests pages of 100 items by default. `--search` and `--max` apply to collection requests that support them. The positional filter selects objects by name or ID before expanding children and relationships. If no selected resource matches, `fetch` does not return all relationships as a fallback.

A nested resource type has parent placeholders in its collection path (for example `protocolmapper` below `client`). `--parent` works for each nested type:

- Without `--parent`, `fetch` reads the type through each of its parents.
- With `--parent`, `fetch` reads the type only through the parents that have this name or id. For `protocolmapper`, the name is the `clientId`.
- When the path has more than one parent, give the values separated by commas.
- If no parent matches the value, the fetch reports a failure.
- A type that the spec cannot list is reported as a failure.

Relationships (`--relationships`):

- `fetch relationships` (or `fetch relationship`) requests relationships alone. `fetch user,relationships` has the same scope as `fetch user --relationships`: only relationships of the selected objects.
- `fetch realm --relationships` returns the relationships of the realm (for example the default groups). It does not return the role mappings of users or groups.
- When a relationship has a parent of a different type that was not fetched, `fetch` reads that parent from the server.

Canonical export (`--canonicalize`):

- The export keeps the order of each list. It sorts only the lists of the fields that have the `unordered` field rule.
- A field that holds the id of a different object is written as the name of that object. `upload` changes the name to the id of its server.
- This is also true for an object that is not in the export. Examples: `federationLink` of a user, and the values of `authenticationFlowBindingOverrides` of a client.

Directory output (`-o dir/`):

- `fetch` creates the directory if needed. It writes one file per resource and `relationships.<format>` if there are relationships.
- If the output directory is a symbolic link, `fetch` checks and writes to the resolved directory. Even with `--force`, it refuses an export that would leave an old `.json`, `.yaml` or `.yml` manifest anywhere in that tree. It does not remove other files, such as `.toml` files.
- On Linux and macOS (Darwin), `fetch` also takes a nonblocking advisory lock on the directory from the final check through publication or rollback. If the lock is busy, the export fails. Other platforms have only the process lock. Writers that ignore the advisory lock can still change files.

A fetch report can be partial. `fetch` writes the available output, then exits non-zero for failures other than optional missing resources. This includes relationship read failures. Check the exit status before you upload an export.

### `upload`

Load manifest files and apply them to Keycloak.

```bash
# Upload a directory of manifests
keycloak-cli upload generated/

# Dry run
keycloak-cli upload generated/ --dry-run

# Continue on error
keycloak-cli upload generated/ --continue-on-error

# Delete run: delete the objects of the manifest
keycloak-cli upload generated/ --delete

# Remove relationships that the manifest does not list
keycloak-cli upload generated/ --reconcile
```

Flags:

| Flag                  | Short | Default | Description                                            |
| --------------------- | ----- | ------- | ------------------------------------------------------ |
| `--dry-run`           |       | `false` | Validate without sending changes                       |
| `--continue-on-error` |       | `false` | Keep applying after individual failures                |
| `--delete`            |       | `false` | Delete run: delete the objects of the manifest         |
| `--reconcile`         |       | `false` | Remove relationships that the manifest does not list   |
| `--format`            | `-f`  | `table` | `table`, `json`, `yaml`                                |
| `--output`            | `-o`  |         | Write results to a file                                |
| `--force`             |       | `false` | Overwrite existing output file                         |

Relationships:

- Use `delete: true` to remove one relationship. If the manifest only requests that deletion, other relationships stay in place, even with `--reconcile`.
- With `--reconcile`, `upload` removes unlisted relationships only for the parent and relationship kind in the desired set. It adds replacements first. If an addition fails, it keeps the existing relationships for that parent, even with `--continue-on-error`.
- Use `--dry-run` to see the planned additions and removals. It resolves names for existing objects without writing to Keycloak.

Apply order and results:

- `upload` validates realm flow bindings and `defaultRole` before the first request, including for a dry run. It applies these fields in a second realm update after the other resources.
- If the object lookup returns 404, `upload` can search the collection by name. A failed collection read is an error, not proof that the object is absent. `upload` does not write that object.
- A redirect from a write request is a failure. `upload` does not follow it to a login page.
- `upload` checks the report destination before contacting Keycloak. By default, it stops at the first failure. With `--continue-on-error`, it attempts more items but still exits non-zero for failures.
- After apply, `upload` tries to write the available results, even on failure. It reports both apply and output errors. A failed report write or a later failed request does not undo earlier changes in Keycloak.

Each result has an action:

| Action          | Meaning |
| --------------- | ------- |
| `created`       | The object was not on the server. `upload` created it. |
| `updated`       | The object was on the server with different values. `upload` sent an update. The result has a `warning` when the update sent a write-only value. |
| `unchanged`     | The server has all values of the manifest. `upload` sent no write request. |
| `applied`       | `upload` added the relationship. |
| `warning`       | A note, not an object. `upload` continued, but it could not resolve a reference or it did not send a field. The text is in the `warning` field. |
| `skipped`       | `upload` sent no write for this item. Examples: a read-only type, a built-in object in a delete run. |
| `failed`        | The request or the lookup failed. The text is in the `error` field. Example: an organization on a realm that has organizations off is `failed` with the text of the server. |
| `deleted`       | `upload` deleted the object or the relationship. |
| `not-found`     | The object or relationship to delete is absent. |
| `not-supported` | `upload` sent no request. In a delete run, the spec has no DELETE operation for the type. In an update of an object in a named collection (for example `policy` or `permission`), the spec declares no item PUT. The `warning` field gives the reason. |
| `dry-run`       | `--dry-run` is set. `upload` sent no write request. |

`upload` compares each object with the server before it writes:

- An object that the manifest does not list stays on the server. Only `--delete` or `delete: true` deletes an object.
- A field that the manifest does not have keeps its server value.
- A list is compared in its order. The fields that Keycloak keeps as a set (for example `redirectUris` of a client) are compared in any order. The `unordered` field rules give these fields (see [Override files](#override-files)).
- A value that the manifest has and the server does not have is always sent.
- A key that only the server has in a nested object is a difference, unless a field rule excuses it: `merged`, or `server-default` for a key that the server adds with its zero value.
- A map field with the `merged` field rule (`attributes` of a realm and of a client) is merged by the server. A key that only the server has is not a difference. If you remove a key from the manifest, `upload` does not remove the key on the server.
- A manifest that holds write-only values (`credentials`, `config.clientSecret`) gives `updated` with a warning on each apply. The server does not return these values, so `upload` cannot compare them. This is a rule, not a defect.

Delete run (`--delete`):

- `upload` deletes children before their parents, and the realm last.
- If the manifest contains the realm, `upload` deletes only the realm. The other objects of that realm get the action `skipped`, because the delete of the realm removes them.
- If the manifest does not contain the realm, `upload` deletes each object of the manifest.
- `upload` does not delete a built-in object (an object that Keycloak makes with each realm). The result is `skipped` with a warning.
- A delete run adds no relationship. It deletes the relationships of the manifest whose objects stay.

### `generate`

Generate test realm manifests. All counts must be nonnegative. Password policy and security defenses are settings of the realm, not separate resources.

```bash
# Generate a basic realm
keycloak-cli generate --realm demo

# Generate with specific counts
keycloak-cli generate --realm demo --with-users 5 --with-clients 2 --with-roles 3

# Overwrite existing files
keycloak-cli generate --realm demo -o generated/ --overwrite
```

Flags:

| Flag                          | Short | Default      | Description                                            |
| ----------------------------- | ----- | ------------ | ------------------------------------------------------ |
| `--realm`                     | `-r`  | `test-realm` | Target realm name                                      |
| `--output`                    | `-o`  |              | Output file or directory (ends with `/` for directory) |
| `--format`                    | `-f`  | `json`       | `json`, `yaml`, `toml`                                 |
| `--overwrite`                 |       | `false`      | Replace existing files                                 |
| `--summary`                   |       | `false`      | Print generation summary                               |
| `--with-users`                |       | `1`          | Number of users                                        |
| `--with-clients`              |       | `1`          | Number of clients                                      |
| `--with-roles`                |       | `1`          | Number of roles                                        |
| `--with-groups`               |       | `1`          | Number of groups                                       |
| `--with-organizations`        |       | `1`          | Number of organizations                                |
| `--with-identity-providers`   |       | `1`          | Number of identity providers                           |
| `--with-client-scopes`        |       | `1`          | Number of client scopes                                |
| `--with-authentication-flows` |       | `1`          | Number of authentication flows                         |
| `--with-password-policies`    |       | `1`          | Include the realm password policy (`0` or `1`)           |
| `--with-security-defenses`    |       | `1`          | Include realm security defenses (`0` or `1`)             |

- Directory: `realm.<format>` and, if needed, `relationships.<format>`. Use an empty directory. `--overwrite` permits only regular files in this pair that the run will replace. A leftover `relationships` file or a generated file in another format (`json`, `yaml`, `toml`) stops the run. Other manifest names are not checked. Unlike `fetch`, `generate` makes every file it writes owner-only (`0600`), also when it replaces a file.
- Single file: realm resources only. In TOML, `resources` holds the resource list. An encoding error leaves the existing file intact.
- Standard output: when the realm has relationships, the document contains both `resources` and `relationships`.

### `compare`

Compare local manifests with fetched Keycloak state. The command exits with an error if the states differ or a required read fails. An incomplete read cannot give a match.

If resources and relationship paths name exactly one realm, `compare` can infer it. Otherwise supply `--realm`. It excludes entries for other realms, keeps entries without a realm and fails if nothing remains.

`compare` checks the selected resource types and the collections under the specified parents, including extra copies. It uses other objects for lookups only. It compares relationships only when the input lists them. List order matters unless the field rule is `unordered`. Reports omit the client `secret`.

```bash
# Compare a directory against a realm
keycloak-cli compare generated/ --realm demo

# JSON report
keycloak-cli compare generated/ --realm demo -f json

# Compare relationships only
keycloak-cli compare generated/relationships.json --realm demo
```

Flags:

| Flag       | Short | Default | Description                                                       |
| ---------- | ----- | ------- | ----------------------------------------------------------------- |
| `--realm`  | `-r`  |         | Target realm (inferred from manifests if omitted)                 |
| `--format` | `-f`  | `table` | `table`, `json`, `yaml`                                           |
| `--output` | `-o`  |         | Write report to a file                                            |
| `--force`  |       | `false` | Overwrite existing output file                                    |

### `invoke`

Perform one generic, spec-driven API call against the loaded OpenAPI spec, or list the spec's operations.

```bash
# List operations whose id, path or summary contain a substring (case-insensitive)
keycloak-cli invoke --list "client role"

# Get one user. Resource+verb is the primary resolution mode: the bundled
# spec defines no operationIds. The resource is the plural path segment.
keycloak-cli invoke --resource users --verb GET --realm demo --param user-id=<uuid>

# Params that are not path placeholders become query parameters
keycloak-cli invoke --resource users --verb GET --realm demo --param max=5 --param username=alice

# Create a user with a JSON body (inline or @file)
keycloak-cli invoke --resource users --verb POST --realm demo --body @new-user.json

# Address an operation by its exact spec path template. This reaches every operation of the spec.
keycloak-cli invoke --path '/admin/realms/{realm}/groups/count' --verb GET --realm demo

# Select the request content type when the operation declares more than one.
# For a text content type, --body is a JSON string with the text.
keycloak-cli invoke --path '/admin/realms/{realm}/workflows' --verb POST --realm demo --content-type application/yaml --body @workflow-as-json-string.json

# Specs that do define operationIds can address operations directly
keycloak-cli invoke getUser --realm demo --param user-id=<uuid>
```

Flags:

| Flag         | Short | Default | Description                                                                                  |
| ------------ | ----- | ------- | -------------------------------------------------------------------------------------------- |
| (op-id)      | (arg) |         | OpenAPI operationId to invoke (optional; only usable with specs that define operationIds)    |
| `--path`     |       |         | Exact spec path template (e.g. `/admin/realms/{realm}/groups/count`), combined with `--verb`. `--list` shows the templates |
| `--resource` |       |         | Resource path segment to resolve (e.g. `users`), combined with `--verb`                      |
| `--verb`     |       | `GET`   | HTTP method declared by the spec for `--path` or `--resource` |
| `--realm`    | `-r`  |         | Fills the `{realm}` path placeholder when the operation's template has one                   |
| `--param`    |       |         | Path or query parameter as `k=v` (repeatable). Keys that match path placeholders are substituted. The other keys must be query parameters that the operation declares. For an array parameter, give comma-separated values |
| `--body`     |       |         | Request body: inline JSON or `@file`. A JSON string for a `text/plain` operation, a JSON object for a form operation |
| `--content-type` |   |         | Request content type, for an operation that declares more than one. It must be one that the operation declares |
| `--list`     |       |         | List the spec's operations whose id, path or summary contain this substring, print JSON and exit |

Rules:

- Use only one of: an operationId, `--path` with `--verb`, or `--resource` with `--verb`.
- `--resource` selects the most specific path that the given parameters can fill. Some operations have the same last segment and verb as a different path. Use `--path` for these operations.
- Environment variables do not set `--path` and `--content-type`. Set them on the command line.
- For a successful HTTP response, `invoke` formats valid JSON if the media type is JSON or absent. It writes other bodies byte for byte, without adding a newline. An empty body prints `null`.
- If a response labelled JSON is malformed or fails schema validation, `invoke` writes the body before reporting the error. A non-2xx response is an error, not normal output.

### `graph`

Inspect the resource graph the loaded spec implies: the relationship edges its path structure contains, single objects resolved by type and name, and the neighbours hanging off a resolved object. Resource types use the plural path-segment vocabulary of API paths (e.g. `users`), the same vocabulary `invoke --resource` uses.

```bash
# List every relationship edge implied by the spec (offline; no server contact)
keycloak-cli graph edges

# Filter edges by parent and child resource type
keycloak-cli graph edges --parent realms --child roles

# Resolve a user by username
keycloak-cli graph resolve users alice --realm demo

# Resolve straight by id (the <name> argument is still required but ignored)
keycloak-cli graph resolve users "" --realm demo --id <uuid>

# Resolve a realm by its own name (the realm is the graph root)
keycloak-cli graph resolve realms demo --realm demo

# Walk the realm root: list its child collections (users, clients, roles, ...)
keycloak-cli graph neighbors realms demo --realm demo

# List the objects related to a resolved user, with the edges that produced them
keycloak-cli graph neighbors users alice --realm demo

# Only walk edges whose child is a given resource type
keycloak-cli graph neighbors users alice --realm demo --child groups
```

Subcommands:

| Subcommand  | Arguments       | Description                                                                                   |
| ----------- | --------------- | --------------------------------------------------------------------------------------------- |
| `edges`     |                 | List relationship edges implied by the spec, as JSON (`--parent`/`--child` filters)           |
| `resolve`   | `<type> <name>` | Resolve one object by plural type plus name (`--realm` required; `--id` skips the name lookup) |
| `neighbors` | `<type> <name>` | Fetch each reachable child collection once; prints `{"nodes": [...], "edges": [...]}`         |

### `admin-token`

Get an admin access token through the password grant flow.

```bash
# Default: admin/admin on master realm, store to .env
keycloak-cli admin-token

# Custom credentials
keycloak-cli admin-token --username admin --password admin --realm master

# Print token only, do not write .env
keycloak-cli admin-token --set-env=false
```

Flags:

| Flag                  | Default                  | Description                    |
| --------------------- | ------------------------ | ------------------------------ |
| `--username`          | `admin`                  | Admin username                 |
| `--password`          | `admin`                  | Admin password                 |
| `--realm`             | `master`                 | Keycloak realm                 |
| `--set-env`           | `true`                   | Write tokens to `.env`         |
| `--access-token-env`  | `KEYCLOAK_ACCESS_TOKEN`  | Env var name for access token  |
| `--refresh-token-env` | `KEYCLOAK_REFRESH_TOKEN` | Env var name for refresh token |

### Token lifetime

For Admin API requests, the CLI uses `KEYCLOAK_ACCESS_TOKEN` if it parses and has not expired. Otherwise it tries `KEYCLOAK_REFRESH_TOKEN`, then a password grant. Both use `KEYCLOAK_REALM` (default `master`). The password grant uses `KEYCLOAK_USERNAME` and `KEYCLOAK_PASSWORD`, then the corresponding `KC_BOOTSTRAP_ADMIN_*` values, then `admin`/`admin`. It preserves password whitespace. Token endpoint errors show the HTTP status, not the response body.

Renewal waits for a process lock and `.env.lock`. Caller cancellation stops the wait or exchange. Passwords and tokens are not logged.

- **Save:** Before saving the renewed pair in `.env`, the CLI writes rotation metadata to `.keycloak-cli-renewal.env`. Both files use `0600`. The CLI preserves unrelated lines and line endings in `.env`. The metadata contains only digests, not plaintext tokens. They bind the pair to the server URL and admin realm. The CLI rejects a known pair for a different server or realm, even if the access token is still valid.
- **Overrides:** If `.env` contains a different token pair, server URL or admin realm, renewal updates only the process and keeps the scope digests in memory. An empty or missing URL or realm in `.env` matches any value.
- **Reuse:** When a refresh replaces the old pair in `.env`, the metadata can also include a digest of both pairs, the server URL and the admin realm. Another process with the old pair can use the replacement only if this digest matches and both pairs have refresh tokens. Otherwise it must renew its own tokens.

### `version`

Print the version.

```bash
keycloak-cli version
```

### `mcp`

The [MCP server](docs/design/mcp-server.md) offers nine tools over stdio or [stateless HTTP](https://blog.modelcontextprotocol.io/posts/2026-07-28/). HTTP has no authentication. Keep it on loopback. A non-loopback address requires `--allow-remote`. The startup guide goes to stderr.

`kc_list` accepts only GET. `kc_invoke` requires `confirm: true` except for known GET and HEAD operations. Every `kc_apply` requires confirmation, even a dry run. Check `isError` and `failures` before passing the `resources` and `relationships` arrays from `kc_fetch` to `kc_apply`. Do not pass the entire response.

```bash
# stdio (default; stdout carries protocol frames, the startup guide and logging go to stderr)
keycloak-cli --spec-path keycloak-oapi/${KEYCLOAK_VERSION}.spec.json mcp

# streamable HTTP on a loopback address (no authentication — keep it local)
keycloak-cli --spec-path keycloak-oapi/${KEYCLOAK_VERSION}.spec.json mcp --transport http --http-addr 127.0.0.1:8081
```

Wire it into an agent harness (also printed at startup):

```bash
# Claude Code
claude mcp add keycloak -- keycloak-cli --spec-path keycloak-oapi/${KEYCLOAK_VERSION}.spec.json mcp
```

```json
{
  "mcpServers": {
    "keycloak": { "command": "keycloak-cli", "args": ["--spec-path", "keycloak-oapi/${KEYCLOAK_VERSION}.spec.json", "mcp"] }
  }
}
```

## Library usage (pkg/kcapi)

The CLI is a thin layer over [`pkg/kcapi`](pkg/kcapi/), a spec-driven Keycloak client library: every operation in the supplied OpenAPI spec is discoverable and invocable generically, plus graph queries over the object relationships the spec's path structure implies.

```go
client, err := kcapi.New(kcapi.Config{
    BaseURL: "https://kc.example.com",
    Spec:    kcapi.SpecSource{Path: "keycloak-oapi/${KEYCLOAK_VERSION}.spec.json"}, // Path, URL, or Raw bytes
})
```

The library reads tokens from the process environment. The CLI loads environment files first. For automatic renewal and storage, see [Token lifetime](#token-lifetime). By default, `Config.Credentials` only validates the grant shape. To supply tokens directly, set `Config.Auth` to your own `auth.Service`; kcapi calls its `AccessToken` method.

```go
// Discovery: list the spec's operations matching a filter (zero fields match everything).
ops, err := client.Operations(kcapi.OpFilter{Resource: "users", Method: kcapi.Get})

// Invoke one operation by Op, Path+Verb or Resource+Verb.
// The bundled Keycloak spec defines no operationIds, so Resource+Verb is the
// primary mode; the resource is the plural path segment (e.g. "users").
user, err := client.Invoke(ctx, kcapi.Call{
    Resource: "users",
    Verb:     kcapi.Get,
    Realm:    "demo",
    Params:   kcapi.P{"user-id": "59b0..."}, // path placeholders first; the rest go to the query string
})

// Get all items of a collection. ListAll pages via first/max (kcapi.DefaultPageSize, 100, per page)
// only when the operation declares both; otherwise it sends one request.
// A nonempty body must be a JSON array.
all, err := client.ListAll(ctx, kcapi.Call{Resource: "users", Verb: kcapi.Get, Realm: "demo"})

// Graph queries. Types speak the same plural path-segment vocabulary as Call.Resource.
node, err := client.Resolve(ctx, kcapi.Ref{Type: "users", Name: "alice", Realm: "demo"})
neighbors, walked, err := client.Neighbors(ctx, node, kcapi.EdgeFilter{Child: "groups"})
edges := client.Edges() // every parent→child edge the spec implies

// Hot-swap the spec from its configured source; in-flight calls keep the spec they started with.
err = client.Reload(ctx)
```

For API errors, inspect `*kcapi.Error` with `errors.As`. Use `errors.Is` for `kcapi.ErrNotFound`, `ErrConflict`, `ErrValidation` and `ErrAuth`. See [kcapi request and response rules](docs/design/kcapi-library.md) for body limits and validation. The declarative `fetch`/`upload`/`compare` flows live in [`pkg/manifest`](pkg/manifest/).

## Supported resources

Resource types are discovered dynamically from the OpenAPI spec. The CLI does not maintain a hard-coded list of endpoints; instead it scans the spec, creates a contract for every resource type with recognizable CRUD operations, and uses the appropriate endpoint for each request. Common types discovered from the bundled Keycloak ${KEYCLOAK_VERSION} spec include:

| Resource type             | Typical operations     |
| ------------------------- | ---------------------- |
| `realm`                   | GET, POST, PUT, DELETE |
| `user`                    | GET, POST, PUT, DELETE |
| `client`                  | GET, POST, PUT, DELETE |
| `group`                   | GET, POST, PUT, DELETE |
| `role`                    | GET, POST, PUT, DELETE |
| `clientscope`             | GET, POST, PUT, DELETE |
| `component`               | GET, POST, PUT, DELETE |
| `identityprovider`        | GET, POST, PUT, DELETE |
| `organization`            | GET, POST, PUT, DELETE |
| `authenticationflow`      | GET, POST, PUT, DELETE |
| `authenticationexecution` | GET                    |
| `protocolmapper`          | GET, POST, PUT         |
| `identityprovidermapper`  | GET, POST, PUT         |
| `requiredactionprovider`  | GET, PUT               |
| `clientpolicies`          | GET, PUT               |
| `clientprofiles`          | GET, PUT               |
| `localization`            | GET, POST, PUT, DELETE |
| `workflow`                | GET, POST, PUT, DELETE |

Support for additional types depends on the operations and schemas the spec declares.

A path with no schema and no GET operation is an action (for example logout or copy), not a resource type. The bundled spec has 35 such paths. A manifest cannot name them (examples: `session`, `node`, `partialimport`). Use `invoke` to reach them.

The CLI matches identity field hints and built-in names against the spec. Canonical export and comparison ignore server-managed fields at every depth except inside `attributes`, `config`, `clientRoles` and `applicationRoles`. The keys in these maps are user data.

For example, the raw response can include `userProfileMetadata` on a user. The canonical export omits this field but keeps a client ID or attribute named `userProfileMetadata`. Use `addVolatile` or `removeVolatile` in `field-overrides.yaml` next to the spec to change the server-managed fields for a resource type.

The identifier of a `group` and of an `organization` is its `id`. The `{org-id}` path value is the organization id, not the alias.

## Supported relationships

Relationship families are inferred from the admin API contract by scanning relationship-like paths in the OpenAPI spec; a built-in registry supplies friendly names and payload shapes for the most common patterns. Both fetch and apply are supported for the following families:

| Relationship                       | Description                          |
| ---------------------------------- | ------------------------------------ |
| `user-group-membership`            | User group memberships               |
| `user-realm-role-mapping`          | User realm role mappings             |
| `user-client-role-mapping`         | User client role mappings            |
| `user-federated-identity`          | User federated identity links        |
| `group-realm-role-mapping`         | Group realm role mappings            |
| `group-client-role-mapping`        | Group client role mappings           |
| `role-composite-mapping`           | Realm role composite memberships     |
| `client-role-composite`            | Client role composite memberships    |
| `client-scope-realm-role-mapping`  | Client scope to realm role mappings  |
| `client-scope-client-role-mapping` | Client scope to client role mappings |
| `client-realm-scope-mapping`       | Client realm scope mappings          |
| `client-client-scope-mapping`      | Client to client scope mappings      |
| `default-group-membership`         | Realm default groups                 |
| `realm-default-client-scope`       | Realm default client scopes          |
| `realm-optional-client-scope`      | Realm optional client scopes         |
| `client-default-scope`             | Client default scope mappings        |
| `client-optional-scope`            | Client optional scope mappings       |
| `organization-member`              | Organization member assignments      |
| `organization-identity-provider`   | Organization identity provider links |
| `organization-group-member`        | Organization group members           |
| `organization-group-child`         | Organization group child groups      |
| `organization-group-realm-role-mapping`  | Organization group realm role mappings  |
| `organization-group-client-role-mapping` | Organization group client role mappings |

New relationship patterns that appear in a different Keycloak spec can be picked up automatically or customized with a `relationship-overrides.yaml` file next to the spec (see [Override files](#override-files)). An entry `{name: X, disabled: true}` in that file fully disables the kind `X`.

The CLI matches a relationship kind against the spec paths on the literal path segments. A spec that gives the path parameters different names still works.

## Override files

The CLI reads three optional YAML files from the directory that contains the spec. They change the table of Keycloak knowledge that the spec does not model. Each load of a spec begins from the built-in values and then applies the files.

The library reads the same files. Each `kcapi.Spec` builds its own tables when it is made. `kcapi.NewSpec` (and thus `kcapi.New` with `SpecSource.Path` and `Client.Reload`) reads the override files of the spec directory. `kcapi.NewSpecFromBytes` uses the built-in values: a spec from bytes or from a URL has no override directory.

Library functions that need the tables take a `*kcapi.Spec`:

- Use `spec.IdentifierOf`, `spec.NameOf` and `spec.DisplayNameOf` for the identifier and the names of a resource.
- `output.WriteResourceTable`, `output.WriteResourcesToDir` and `output.WriteComparisonReport` take a `*kcapi.Spec`.
- With a nil `Spec`, `manifest.LoadPaths` and `manifest.ParseRelationshipManifest` return an error. `manifest.NormalizeForApply`, `manifest.NormalizeRoundTrip`, `manifest.CompareRoundTrip` and `manifest.NormalizeExport` panic with a clear message.

### `relationship-overrides.yaml`

| Key           | Content |
| ------------- | ------- |
| `overrides`   | List of relationship kinds to add, change or disable. Fields: `name`, `resourceA`, `resourceB`, `direction`, `readPath`, `writeTemplate`, `writeMethod`, `deleteTemplate`, `deleteMethod`, `itemParamName`, `itemParamAliases`, `payloadField`, `bulkPayload`, `paramTypes`, `disabled`. `name` is necessary. `readPath` and `writeTemplate` are necessary unless `disabled` is `true`. |
| `fieldRules`  | List of field rules to add, change or disable. Fields: `role`, `type`, `field`, `key`, `target`, `byId`, `mapValues`, `when`, `nameField`, `path`, `disabled`. |
| `queryParams` | Map from a role to the name of the query parameter that has this role. An empty name disables the rule. |
| `pathPreferences` | List that replaces the default path preferences. A path preference says which of several operations of the spec is the main operation of a resource type. Fields: `contains` (list of path parts, with `{}` for each placeholder) and `score`. An operation whose path holds one of the parts gets `score` added. The operation with the highest score is the main one. |
| `edgeNames`   | Map from `parent->child`, for example `users->groups`, to the display name in `graph edges`, `Client.Edges` and the edges that `Client.Neighbors` walks. This changes the name only, not the direction. |

A field rule is in use only when the spec agrees with it: the schema of `type` has `field` and `when`, and the spec has the type `target` and the path `path`.

Roles of a field rule:

| Role             | Meaning |
| ---------------- | ------- |
| `reference`      | `field` of `type` holds the name of an object of type `target`, or its id when `byId` is `true`. With `mapValues: true`, `field` is a map and each value of the map is the reference. |
| `deferred`       | `field` of `type` names an object of type `target` that does not exist when the `type` object is created. The field is sent later. |
| `owned-parent`   | An object of `type` that has `when` set to `true` owns one object of type `target`. The collection of `target` does not list it. A GET on `path` reads it. |
| `owner`          | An object of `type` that has `when` set to `true` is owned by an object of type `target`. `field` holds the id of the owner. A manifest writes the name of the owner in `nameField`. |
| `parent-address` | `path` and the paths below it address the parent of type `type` by its `field`. |
| `id-alias`       | `type` writes its id in `field`. |
| `unordered`      | `field` of `type` is a set. Keycloak does not keep the order of its items, so the order is not a difference in an apply. The export sorts these lists. |
| `merged`         | `field` of `type` is a map that the server merges with its own keys. A key that only the server has is not a difference. Default entries: `attributes` of a realm and `attributes` of a client. |
| `server-default` | The server adds `key`, with its zero value, to each object in `field` of `type`. A `key` that only the server has, with a zero value, is not a difference. Default entries: `key` `verified` in `domains` of an organization, and `key` `consentRequired` in `protocolMappers` of a client and of a client scope. |
| `not-portable`   | The value under `key` in the map `field` of `type` is correct only in the realm that it came from. An apply does not send it. |
| `full-representation` | The list of `type` leaves out data in its brief form. A fetch always asks for the full form. |
| `omit-on-create` | The server gives `field` of `type`. A create request does not send it. |

Roles of `queryParams`, with the default names: `page-offset` (`first`), `page-size` (`max`), `search` (`search`), `exact-match` (`exact`), `full-representation` (`briefRepresentation`). An operation gets a parameter only when the spec declares it for that operation.

```yaml
overrides:
  - name: user-federated-identity
    disabled: true
fieldRules:
  - role: unordered
    type: client
    field: redirectUris
  - role: reference
    type: client
    field: authenticationFlowBindingOverrides
    target: authenticationflow
    byId: true
    mapValues: true
queryParams:
  page-size: max
edgeNames:
  users->groups: user-group-membership
```

### `field-overrides.yaml`

| Key         | Content |
| ----------- | ------- |
| `overrides` | List of entries, one for each resource type. Fields: `type` (necessary), `addVolatile`, `removeVolatile`, `addWriteOnly`, `removeWriteOnly`, `identifiers`, `display`. |
| `sortKeys`  | List of field names. It replaces the fields that give the order of a list of objects in a comparison. |
| `nameFields` | List of field names. It replaces the fields that can name an object. The default is `name`, `alias`, `clientId`, `username`, `realm`. |

- `addVolatile` and `removeVolatile` change the server-managed fields that the CLI strips.
- `addWriteOnly` and `removeWriteOnly` change the write-only fields (fields that the server accepts but does not return).
- `identifiers` replaces the identifier fields of the type.
- `display` replaces the field that gives the display name of the type.

```yaml
overrides:
  - type: client
    identifiers: [id, clientId]
    display: clientId
    removeVolatile: [access]
sortKeys: [name, username, clientId, alias]
nameFields: [name, alias, clientId, username, realm]
```

### `built-in-resources.yaml`

The file changes the table of the objects that Keycloak makes with each realm. A comparison ignores these objects, and a delete run does not delete them.

| Key         | Content |
| ----------- | ------- |
| `resources` | List of entries. Fields: `type`, `names`, `remove`, `doNotCreate`. |

- `names` adds names to the table of the type.
- `remove` takes names out of the table.
- `doNotCreate: true` puts the entry in a second table: the objects that the server makes with their parent. `upload` does not create these objects.

```yaml
resources:
  - type: client
    names: [my-platform-client]
    remove: [broker]
  - type: resource
    names: [Default Resource]
    doNotCreate: true
```

## Manifest format

### Resource manifest

Use a single JSON or YAML resource, a nonempty array of resources, or an object with `resources` and/or `relationships` arrays.

```json
[
  {
    "type": "realm",
    "realm": "demo",
    "data": {
      "realm": "demo",
      "enabled": true,
      "displayName": "Demo Realm"
    }
  },
  {
    "type": "user",
    "realm": "demo",
    "data": {
      "username": "alice",
      "enabled": true,
      "email": "alice@example.com"
    }
  },
  {
    "type": "client",
    "realm": "demo",
    "data": {
      "clientId": "my-app",
      "name": "My Application",
      "enabled": true
    }
  }
]
```

Fields:

- `type` — Resource type (must match a type discoverable from the spec).
- `realm` — Target realm name.
- `data` — The resource payload. Must conform to the schema for the resource type and operation.
- `parentType` — Optional. Disambiguates the parent resource type for nested resources (e.g. a `protocolmapper` under a `clientscope` vs a `client`).
- `key` — Selects one item from a collection that lists keys. For example, `"key": "en"` selects the English `localization` map.
- `collection` — Selects one of the collections that the spec declares for the same type. For example, `abstractpolicy` uses `"collection": "policy"` or `"collection": "permission"`.
- `delete` — If `true`, the resource is deleted instead of created/updated.

Keep `key` and `collection` when `fetch` supplies them. They belong outside `data`. Omit them for other resources. Neither field accepts an arbitrary URL.

### Relationship manifest

Relationship manifests use a `relationships` envelope.

```json
{
  "relationships": [
    {
      "path": "demo/users/alice/groups/admin-group"
    },
    {
      "path": "demo/users/alice/role-mappings/realm",
      "data": [
        { "name": "admin-role" }
      ]
    },
    {
      "path": "demo/roles-by-id/admin-role/composites",
      "data": [
        { "name": "composite-role" }
      ]
    }
  ]
}
```

Relationship paths are resolved against the actual spec templates discovered from the OpenAPI document. The example paths above match templates such as `{realm}/users/{user-id}/groups/{groupId}`, `{realm}/users/{user-id}/role-mappings/realm`, and `{realm}/roles-by-id/{role-id}/composites`. The CLI validates each path and payload against the spec operation contract.

### Loading manifests

Manifests can be loaded from files or directories. The CLI accepts both JSON and YAML formats.

```bash
# Single file
keycloak-cli upload realm.json

# Directory (loads all `.json`, `.yaml` and `.yml` files)
keycloak-cli upload generated/

# Multiple files
keycloak-cli upload realm.json relationships.json
```

Rules:

- Name a `.json`, `.yaml` or `.yml` file or a directory. The loader searches subdirectories. At least one supported file must exist across all inputs. TOML is output only.
- An export with an explicit empty `resources` or `relationships` array and no other entries is a valid upload. It sends no requests and produces an empty result list. A bare empty array is not a manifest. `compare` requires at least one entry.
- A file that does not parse stops the load with an error.
- Multi-document YAML is not supported.

## Environment setup

Before parsing arguments, the CLI loads `.env`, `.local.env` and `.development.env` in that order. A missing file does not prevent later files from loading. Existing environment values win, then the first file to set a variable. An unreadable or invalid file stops startup. The error names the file without quoting its contents.

Useful variables:

| Variable                      | Description                                  |
| ----------------------------- | -------------------------------------------- |
| `KEYCLOAK_BASE_URL`           | Keycloak server URL                          |
| `KEYCLOAK_ACCESS_TOKEN`       | Bearer token for authenticated requests      |
| `KEYCLOAK_REFRESH_TOKEN`      | Refresh token for token renewal              |
| `KEYCLOAK_USERNAME`           | Admin username for token command and auto-fetch |
| `KEYCLOAK_PASSWORD`           | Admin password for token command and auto-fetch |
| `KC_BOOTSTRAP_ADMIN_USERNAME` | Alternative admin username for token command |
| `KC_BOOTSTRAP_ADMIN_PASSWORD` | Alternative admin password for token command |
| `KEYCLOAK_REALM`              | Default realm for token command and auto-fetch |

The environment variable names `DELETE`, `FORCE`, `OVERWRITE`, `DRY_RUN`, `RECONCILE` and `ALLOW_REMOTE` do not set their flags. Set these flags on the command line.

Example `.env`:

```bash
KEYCLOAK_BASE_URL=http://keycloak.172.21.0.3.nip.io:8080
KEYCLOAK_USERNAME=admin
KEYCLOAK_PASSWORD=admin
KEYCLOAK_REALM=master
```

## Updating the OpenAPI spec

Download a new Keycloak OpenAPI spec:

```bash
KEYCLOAK_VERSION=26.7.4 mise run generate:oapi
```

Force overwrite an existing spec:

```bash
KEYCLOAK_VERSION=26.7.4 mise run generate:oapi -- --force
```

## Development

The only way to run the tests is the task `ci:test`. It is not permitted to run `go test` on a developer machine: a test process without a limit can use all the memory of the computer.

```bash
mise run ci:test                # go vet and the unit tests (the suite `unit`)
mise run ci:test adr            # offline conformance checks with both OpenAPI specs
mise run ci:test race           # focused audit and ADR tests with the Go race detector
mise run ci:test e2e            # live Keycloak 26.7.1, OpenAPI spec 26.7.4
mise run ci:test e2e-2662       # live Keycloak 26.6.2, OpenAPI spec 26.6.2
mise run ci:test down           # remove the engine container; the cache stays
mise run ci:test down --volumes # remove the engine container and the cache volume
```

The `unit` suite runs `go vet`, tests the live runner with captured Go test output, then runs the project unit tests. All three steps run in the same memory-limited container without a Keycloak server.

The `adr` suite runs `TestConformance_*`, `TestADR*`, `TestFieldRules_*`, `TestEdgesInferredFromSpec` and `TestAuditFederatedIdentityExportAndReplay` in `pkg/kcapi` and `pkg/manifest` against [26.6.2](keycloak-oapi/26.6.2.spec.json) and [26.7.4](keycloak-oapi/26.7.4.spec.json). It checks both specs even if one fails. A test failure, a skip or a package with no matching tests fails the suite.

For each spec, the offline round-trip tests request all 11 single types, 55 pairs and 165 triples from the test fixture. They check these 231 selections on populated and fresh destinations. Fresh destinations also have six fixed cases. Adding prerequisites can produce the same set of types for different selections.

The 26.6.2 spec comes from commit `8265dd0`. The [original ADR conformance report](docs/adr/conformance-2026-12-20.md) covers singles and pairs, with 26.6.2 tested offline only.
See the [follow-up report](docs/adr/followups-2026-12-20.md) for the two live versions, collection errors and mixed resource triples.

The `race` suite selects `TestAudit*` and `TestADR*` in `pkg/auth/...`, `pkg/kcapi`, `pkg/manifest` and `pkg/mcpserver`. It uses only the 26.7.4 spec.

Requirements:

- Podman.
- The Dagger CLI. `mise.toml` pins the version: run `mise install`.
- Linux with cgroup v2 and a systemd user session that delegates the memory controller.
- `numfmt` and `flock`.
- Go on the host, for the small program in `ci/`.
- Network access, for the container images and the Go modules of `ci/`.

How it works:

- The task starts one Dagger engine container (`keycloak-cli-ci-engine`) with Podman. The Go program in `ci/` then runs each command in a container inside that engine: `go vet`, `go test`, and for either live suite a Keycloak server.
- The runner, Dagger engine, test processes and Keycloak share one systemd user slice. `CI_MEMORY` defaults to `1984m` (1,984 MiB), leaving 64 MiB below the maximum of `2g` (2 GiB). Swap is off. Only one run can use the slice at a time.
- Before any test starts, the task checks the kernel memory and swap limits and confirms that the runner and engine are in the slice. The Dagger session must identify the engine started for this run. A failed check stops the run.
- The task prints the shared memory peak, the `max`, `oom` and `oom_kill` counters from `memory.events`, and the exit status. If the kernel kills a process for lack of memory, the task fails even if the tests pass. It removes the engine container on exit and keeps the cache.
- Files with the name `.env` or `.*.env`, in each directory, are not uploaded to the engine. The same is true for `.git`, `tmp`, `dist`, `graft` and the `keycloak-cli` binary.

Live suites (`e2e` and `e2e-2662`):

- Run the two commands separately. Each suite selects a fixed server image by digest and the spec shown above. The `adr` suite does not start a live server.
- Each run starts with an empty database. Read-only checks use `master`; writes use disposable realms. Both suites set the variables below.
- Unset `CI_RUN` to run all `TestLive_*` tests. To select a subset, set `CI_RUN` to a `go test -run` pattern. A subset does not verify the full suite.
- Both live suites fail if any test is skipped, no `TestLive_*` test passes or Go reports `[no tests to run]`. If the realm name does not match, Go can report `PASS` for the parent test without comparing any realm.

```bash
CI_RUN=TestLive_PartialManifestConverges mise run ci:test e2e
CI_RUN='^TestLive_ExportMatchesItsRealm$/^master$' mise run ci:test e2e-2662
```

| Variable                 | Default | Value in both live suites | Description |
| ------------------------ | ------- | -------------- | ----------- |
| `KEYCLOAK_LIVE_BASE_URL` |         | `http://keycloak:8080` | URL of the live Keycloak server. It starts the live tests |
| `KEYCLOAK_LIVE_USERNAME` | `admin` | `admin` | Admin username |
| `KEYCLOAK_LIVE_PASSWORD` | `admin` | `admin` | Admin password |
| `KEYCLOAK_LIVE_REALMS`   | all realms of the server | `master` | Comma-separated realms that the read-only tests use |
| `KEYCLOAK_LIVE_COST_REALM` |       | `master` | `TestLive_FetchCostOfLargeRealm` measures the disposable `master` realm, not a populated production realm. |

Safety rules of the live tests:

- They write only in throwaway realms with the name `kcapi-conformance-<unix timestamp>`. The HTTP transport of the tests refuses each write request outside such a realm.
- They delete each throwaway realm when the test ends. A new run also deletes the throwaway realms that a stopped run left, when they are older than 2 hours.
- All live tests together send a maximum of 8 requests per second.
- The existing realms are read-only.

Second guard: `TestMain` of the 6 packages that load the spec calls `testutil.LimitMemory`. It sets the Go memory limit to 1500 MiB. On Linux, it also starts a watchdog that reads the resident memory of the test process each 100 ms and stops the process with a message when the memory is more than 2 GiB.

Run linter:

```bash
golangci-lint run
```

Format code:

```bash
go fmt ./...
```

## Architecture

```properties
cmd/            — CLI commands (Kong)
pkg/kcapi/      — Spec-driven client library: discovery, invoke, graph, runtime, errors
pkg/manifest/   — Declarative fetch/apply/compare flows on top of kcapi
pkg/auth/       — Token acquisition and .env storage
pkg/output/     — Table/JSON/YAML/TOML formatting
pkg/realmgen/   — Test realm generation
keycloak-oapi/  — Bundled Keycloak OpenAPI specs
```

## Current scope

The CLI discovers operations from the supplied spec. Manifest support also depends on Keycloak-specific relationship kinds, field rules, identity hints and built-in names. See [Override files](#override-files).
