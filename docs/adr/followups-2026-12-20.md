---
type: Report
title: Keycloak conformance follow-ups, 2026-12-20
description: Live version pairs, user profile metadata, collection errors, audit evidence and mixed resource triples.
tags: [adr, conformance, verification]
timestamp: 2026-12-20T00:00:00Z
---

# Keycloak conformance follow-ups, 2026-12-20

All 12 live tests passed on each server after the metadata and role-key fixes. The offline checks passed for both OpenAPI inputs. Issue 0039 remains open because the original audit did not identify all seven omissions.

The [original report](conformance-2026-12-20.md) tested 26.6.2 offline only. Work on [issues 0037–0040](../issues/index.md) started from `badcef7`. The five final runs used the source and tests in `6b503de`. The logs cited below are local evidence, not repository files.

## Results after both fixes

| Suite | Input | Result | Shared peak (bytes) | Local log and lines |
| --- | --- | --- | ---: | --- |
| `e2e-2662` | Keycloak 26.6.2, OpenAPI 26.6.2 | 12 passed, 0 failed, 0 skipped | 1,367,461,888 | `tmp/follow-proof-2662.log:3–5089,5231` |
| `e2e` | Keycloak 26.7.1, OpenAPI 26.7.4 | 12 passed, 0 failed, 0 skipped | 1,530,863,616 | `tmp/follow-proof-2671.log:3–5235,5384` |
| `adr` | OpenAPI 26.6.2 and 26.7.4 | 129 top-level tests per input, 258 passed, 0 failed, 0 skipped | 1,749,241,856 | `tmp/follow-proof-adr.log:3–80770,80771–161609,161656` |
| `unit` | OpenAPI 26.7.4 | Vet passed; 10 packages with tests passed | 1,773,338,624 | `tmp/follow-proof-unit.log:11–22,62` |
| `race` | OpenAPI 26.7.4 | 49 selected top-level tests passed, 0 failed, 0 skipped | 2,080,378,880 | `tmp/follow-proof-race.log:53–48240,48279` |

Every run in the table exited 0. Lines 1–2 of each log show the shared 1,984 MiB limit, swap off and matching engine IDs. The last line cited for each run shows zero OOM events and zero OOM kills. The race run recorded `memory.events: max=2353` and a `memory.peak` 4,096 bytes above the configured `memory.max` of 2,080,374,784 bytes. The other four runs recorded `max=0`. All five measured peaks were below 2 GiB.

The [race command](../../ci/main.go) selected `TestAudit*` and `TestADR*`, not the full test suite. No tests matched in `pkg/auth` itself. Tests ran in `pkg/auth/internal`, `pkg/kcapi`, `pkg/manifest` and `pkg/mcpserver`. The result applies only to the cases that ran.

The three canonical replays that failed on 26.6.2 now report **242 unchanged results and zero writes** each. The same checks on 26.7.1 report **249 unchanged results and zero writes** each. These counts apply to the existing realm, the second apply to a new realm and the YAML replay, not to an explicit credential write. See `tmp/follow-proof-2662.log:1409,3221,4257` and `tmp/follow-proof-2671.log:1450,3315,4373`.

## Live baseline before the metadata change (0037)

The [runner](../../ci/main.go) pins each image by digest. The [version test](../../pkg/manifest/live_probe_test.go) checks the version from `GET /admin/serverinfo` and the selected OpenAPI filename. Each row is a separate full `TestLive_*` run.

| Suite | Server | OpenAPI | Passed | Failed | Skipped | Shared peak (bytes) | Exit |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: |
| `e2e-2662` | 26.6.2 | [26.6.2](../../keycloak-oapi/26.6.2.spec.json) | 9 | 3 | 0 | 1,837,244,416 | 1 |
| `e2e` | 26.7.1 | [26.7.4](../../keycloak-oapi/26.7.4.spec.json) | 12 | 0 | 0 | 2,080,374,784 | 0 |

Both runs verified the engine and the shared 1,984 MiB limit with swap off. Neither recorded an OOM event or kill. See `tmp/follow-live-2662.log:5168–5174,5331` and `tmp/follow-live-2671.log:5226–5232,5385`.

The original runner rejected `e2e-2662` (`tmp/follow-red-ci.log:2`). The revised runner accepts only named suites, not arbitrary images. A filter that matched no live tests produced a Go `PASS` but the runner rejected it with exit 1 (`tmp/follow-no-match.log:5–10`).

### Why three users changed on replay

`TestLive_ApplyTwiceAndRoundTrip`, `TestLive_ExportAppliesToEmptyRealm` and `TestLive_YAMLExportRoundTrip` each expected no writes on canonical replay. Instead, the client sent three user PUTs. It reported a difference in `userProfileMetadata` (`tmp/follow-live-2662.log:1241–1247,1419,3261,4322`).

On 26.6.2 the [full user list](https://github.com/keycloak/keycloak/blob/26.6.2/services/src/main/java/org/keycloak/services/resources/admin/UsersResource.java#L565-L585) retains [generated profile metadata](https://github.com/keycloak/keycloak/blob/26.6.2/server-spi-private/src/main/java/org/keycloak/userprofile/DefaultUserProfile.java#L229-L242). The [individual GET](https://github.com/keycloak/keycloak/blob/26.6.2/services/src/main/java/org/keycloak/services/resources/admin/UserResource.java#L347-L367) omits it unless requested. The [update handler](https://github.com/keycloak/keycloak/blob/26.6.2/services/src/main/java/org/keycloak/services/resources/admin/UserResource.java#L215-L233) reads [user attributes](https://github.com/keycloak/keycloak/blob/26.6.2/core/src/main/java/org/keycloak/representations/idm/AbstractUserRepresentation.java#L115-L135), not this top-level metadata. On 26.7.1 the [representation converter](https://github.com/keycloak/keycloak/blob/26.7.1/server-spi-private/src/main/java/org/keycloak/models/utils/ModelToRepresentation.java#L356-L368) clears the metadata from the list result.

The [field registry](../../pkg/kcapi/identity.go) now excludes this top-level user field from canonical state. The [regression test](../../pkg/manifest/adr_profile_metadata_test.go) keeps the raw response, `firstName` and a custom attribute also named `userProfileMetadata`. It checks two applies against the item GET and counts writes. The initial fake-server test failed before the change and passed after it (`tmp/follow-red-metadata.log:4–59`, `tmp/follow-green-metadata.log:13–20`). The accompanying live check verified the server version only.

### Client IDs are not field names

Review found that the first fix could remove nested client IDs during export. The extended test returned empty `clientRoles` and `applicationRoles` maps instead of retaining the ID `userProfileMetadata` in both maps and `access` in `clientRoles` (`tmp/follow-red-keys.log:6–44,51`). The [normalizer](../../pkg/kcapi/knowledge.go) now preserves these map keys and their role lists. The extended test passed on both offline inputs (`tmp/follow-proof-adr.log:1386–1394,82186–82194`). This checks export and replay on a fake server, not live support for inline role assignments.

## Collection errors (0038)

The [probe](../../pkg/manifest/live_probe_test.go) used the same `master` administrator for direct GETs and spec-driven fetches. All paths below start with `/admin/realms/master/`. The probe obtained the client UUIDs from `GET clients`.

| GET path | Parent | 26.6.2 | 26.7.1 |
| --- | --- | --- | --- |
| `authentication/required-actions/delete_account/config` | `delete_account` | 400 | 400 |
| `authentication/required-actions/UPDATE_PASSWORD/config` | `UPDATE_PASSWORD` | 200 | 200 |
| `clients/{uuid}/test-nodes-available` | `account` | 200, configure=true | 200, configure=true |
| `clients/{uuid}/test-nodes-available` | `master-realm` | 200, configure=true | 403, configure=false |

- **`requiredactionconfig`.** The provider list includes `delete_account`. The [configuration handler](https://github.com/keycloak/keycloak/blob/26.7.1/services/src/main/java/org/keycloak/services/resources/admin/AuthenticationManagementResource.java#L1420-L1426) returns `{"error":"RequiredAction is not configurable"}` when the provider lacks [configuration metadata](https://github.com/keycloak/keycloak/blob/26.7.1/server-spi-private/src/main/java/org/keycloak/utils/RequiredActionHelper.java#L36-L61). The password action returned a configuration object.
- **`globalrequestresult`.** The [node check](https://github.com/keycloak/keycloak/blob/26.7.1/services/src/main/java/org/keycloak/services/resources/admin/ClientResource.java#L702-L715) requires permission to configure the client. On 26.7.1 the [permission check](https://github.com/keycloak/keycloak/blob/26.7.1/services/src/main/java/org/keycloak/services/resources/admin/fgap/ClientPermissions.java#L418-L452) excludes [internal clients](https://github.com/keycloak/keycloak/blob/26.7.1/services/src/main/java/org/keycloak/services/resources/admin/fgap/ClientPermissions.java#L719-L729) such as `master-realm` and returned `{"error":"HTTP 403 Forbidden"}`. On 26.6.2 the [earlier check](https://github.com/keycloak/keycloak/blob/26.6.2/services/src/main/java/org/keycloak/services/resources/admin/fgap/ClientPermissions.java#L413-L443) allowed this administrator through `canManage`.

Both errors also occurred on direct requests. Neither indicates a malformed client request or counts as a successful read. The probe checks the successful parent IDs or aliases, the exact error path, status and JSON body, and the number of failures. The [collection test](../../pkg/manifest/live_conformance_test.go) rejects unrelated 400 and 403 responses.

| Server after both fixes | Types without reported failures | Partial types | Total types probed | Unavailable reads | Forbidden reads | Failed reads |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 26.6.2 | 49 | 3 | 68 | 90 | 0 | 1 |
| 26.7.1 | 48 | 4 | 69 | 96 | 1 | 1 |

One type can require multiple reads. See `tmp/follow-proof-2662.log:4450–4458,4763,4866–4868` and `tmp/follow-proof-2671.log:4572–4581,4744,4890,5007–5009`.

## Audit observations (0039)

The [audit evidence](../aegis/work/2026-12-20-followups/audit-observations.md) identifies three omitted reviewer findings. The original audit did not name all seven. Neither the additional notes nor the number of diagnostic tests establishes that list. Issue 0039 remains open.

The JSON diagnostic used the **previous** [fetch example](../../README.md#fetch) at `badcef7`, line 75. Without `-f json` it wrote a table to a `.json` file (`tmp/follow-diagnostic.log:119–128`). The example now selects JSON explicitly. This documentation change does not change CLI behavior or fix the other findings.

## Mixed resource triples (0040)

Both offline tests initially counted 66 selections instead of 231 on each spec (`tmp/follow-red-triples.log:1384–1388,6145–6149,7712–7716,12512–12516`). The revised tests request each of 11 singles, 55 pairs and 165 triples once per destination and spec.

| OpenAPI | Populated selections | Fresh selections | Distinct sets after prerequisites | Fresh cases with six fixed cases | Distinct sets including fixed cases |
| --- | ---: | ---: | ---: | ---: | ---: |
| 26.6.2 | 231 | 231 | 184 | 237 | 185 |
| 26.7.4 | 231 | 231 | 184 | 237 | 185 |

The [populated](../../pkg/manifest/conformance_roundtrip_subsets_test.go) and [fresh](../../pkg/manifest/adr_roundtrip_test.go) cases check the source, compare canonical resources and relationships including identities and payloads, and require zero repeat writes. Fresh cases add prerequisites and reload the serialized export. Different selections can require the same set of types. This does not cover all larger selections.

Both subset tests passed in the final offline run. See `tmp/follow-proof-adr.log:1396,47630,52629,80388` for 26.6.2 and `tmp/follow-proof-adr.log:82196,128430,133468,161227` for 26.7.4. The earlier diagnostic run (`tmp/follow-matrix.log:80785,161646`) exited 1 because the temporary relationship-only comparison test failed. That finding remains open under 0039.

## Reproduce the checks

Use the [guarded runner](../../README.md#development). Run each command separately, with no other suite running. The live suites use disposable servers; only throwaway realms receive writes.

```bash
unset CI_RUN
export CI_MEMORY=1984m
mise run ci:test unit
mise run ci:test adr
mise run ci:test race
mise run ci:test e2e-2662
mise run ci:test e2e
```
