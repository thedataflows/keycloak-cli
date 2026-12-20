---
type: Reference
title: ADR conformance checks, 2026-12-20
description: Measured results, test cases and limits for ADRs 0001–0005 at commit 928cd3b.
tags: [adr, conformance, report]
timestamp: 2026-12-20T00:00:00Z
---

# ADR conformance checks, 2026-12-20

**The defined checks for ADRs 0001–0005 passed on commit `928cd3b`.**
Both OpenAPI inputs passed the offline checks. The live checks used one
Keycloak version. These results cover the operations, data and combinations
below, not all possible servers, hidden values or combinations of objects.

See the [issue index](../issues/index.md), [evidence questions](../adr-questions.log)
and [previous report](conformance-2026-12-19.md).

## Inputs and runs

The two OpenAPI 3.0.3 files both say `info.version: 1.0`. Identify each
input by its file and Git blob, not by that field.

| Admin REST API input | Git blob |
| --- | --- |
| [26.6.2](../../keycloak-oapi/26.6.2.spec.json) | `c9af6879b564ec4acba9ff2fb653cfe1e208e90b` |
| [26.7.4](../../keycloak-oapi/26.7.4.spec.json) | `41f344fca5a927caa85cf9546030971a135afd1e` |

To reproduce these checks, use commit `928cd3b`, unset `CI_RUN` and set
`CI_MEMORY=1984m`. Run these commands separately with the
[contained runner](../../mise-tasks/ci/test.sh). The [suite definitions](../../ci/main.go)
select the test packages, OpenAPI inputs and server image.

| Command | Result | Shared peak (bytes) |
| --- | --- | ---: |
| `mise run ci:test adr` | 128 top-level tests per spec, 256 passes, no skips | 1,456,705,536 |
| `mise run ci:test unit` | Vet passed; 10 packages with tests passed | 2,080,378,880 |
| `mise run ci:test race` | 48 selected tests passed with the race detector, no skips | 2,080,374,784 |
| `mise run ci:test e2e` | 11 live tests passed, no skips | 1,794,043,904 |

All four commands exited with status 0. The runner verified the Dagger
engine and its shared 1,984 MiB memory limit with swap off. All measured
peaks were below 2 GiB. The kernel reported no OOM events or kills.

The offline `adr` suite runs `TestConformance_*`, `TestADR*`, `TestFieldRules_*`,
`TestEdgesInferredFromSpec` and `TestAuditFederatedIdentityExportAndReplay`
in `pkg/kcapi` and `pkg/manifest`. Unit and race tests use the 26.7.4 spec.
The race suite selects `TestAudit*` and `TestADR*` in the authentication,
API, manifest and MCP packages. The live suite runs all `TestLive_*` cases
on disposable Keycloak 26.7.1 with the 26.7.4 spec. **26.6.2 was offline only.**

## [ADR 0001: Dynamic API access](0001-spec-driven-dynamic-api-access.md) · Issue 0032

| Requirement | Check |
| --- | --- |
| Reach every declared path and method. Do not restrict filters or request formats to a fixed subset. | `TestConformance_EveryOperationIsReachable` compares raw OpenAPI pairs with discovery and HTTP requests from `Invoke`. Check method, path, query, content type and body, also after parameter renaming. `TestADR0001DeclaredVerbs` exercises additional verbs. |
| Accept new operations without code or version switches. Reject undeclared requests before sending them. Return the declared response. | `TestADR0001NewOperation` adds a path, inherited filter and body. Check valid and invalid requests and status-specific responses. See also `TestConformance_UndeclaredParamIsRejectedBeforeTheRequest` and `TestConformance_ResponseIsCheckedAgainstTheSpec`. |
| No endpoint or parameter literals in request construction. No behavior selected by Keycloak version. | `TestADR0001RequestLiterals` and `TestConformance_NoAdminPrefixOrPagingLiteralOutsideRegistry` inspect source. `TestConformance_ManifestWorksOnRenamedSpec` checks the caller. |

The [wire test](../../pkg/kcapi/conformance_invoke_test.go) passed twice
per spec: once as supplied and once after renaming path and query parameters.
These totals count each operation once, not once per run. A filter is one
distinct query name on one operation. Each declared format is a separate
sample, not an exhaustive test of values. `InvokeResponse` checked status,
media type and bytes for the declared successful responses with content.

| Spec | Paths | Method/path pairs reached | Filters | Request formats | Success response formats |
| --- | ---: | ---: | ---: | ---: | ---: |
| 26.6.2 | 265 | 401/401 | 347 | 125 | 229 |
| 26.7.4 | 273 | 413/413 | 353 | 129 | 237 |

The [extension tests](../../pkg/kcapi/adr_invoke_test.go) also exercised
HEAD, OPTIONS, TRACE and PATCH, different schemas for 200 and 201, and
rejection of arrays where the schema requires an integer. The separate
`TestLive_EveryRealmGetOperationInvokes` probe covered only GETs with a
realm placeholder and no other path parameter: 36 of 40 succeeded and
4 were unavailable.

## [ADR 0002: Idempotent apply and explicit deletion](0002-idempotent-apply-explicit-delete.md) · Issue 0033

| Requirement | Check |
| --- | --- |
| Create missing objects and update existing ones. No duplicate, failure on an existing object or change of state on repeat. | `TestConformance_ApplyTwiceIsIdempotent` checks IDs, names, state and exports around the repeat. `TestLive_ApplyTwiceAndRoundTrip` checks zero creates, zero failures and equal exports. |
| An omission must not delete an object. Only an explicit delete removes it. | `TestConformance_OmittedObjectStays`, `TestConformance_DeleteTwice` and `TestLive_OmittedObjectStaysAndDeleteIsExplicit` check the same ID after omission and absence after deletion. |
| Retain server defaults. Distinguish an explicit zero from an omitted value. Do not infer a hidden value from a GET. | `TestLive_PartialNestedMapConverges`, `TestLive_PartialManifestConverges`, `TestADRStoredAndOmittedZeroValues` and `TestADRWriteOnlyReplayAndRotation`. |

The second live apply of the generated manifest returned 20 unchanged
and 4 updated results, zero creates and zero failures. The four writes
were for explicit write-only values. The exported state stayed equal.
Reapplying the canonical export returned 249 unchanged results and sent
zero writes. A server may also discard an explicit zero. A repeated PUT
with a warning is not evidence that the stored value changed. Only the
[offline credential test](../../pkg/manifest/adr_apply_test.go) inspected
private state across replay, rotation and omission. A live GET cannot prove
equality of masked or omitted values.

## [ADR 0003: Export and import](0003-idempotent-export-import-round-trip.md) · Issue 0034

| Requirement | Check |
| --- | --- |
| Do not limit replay to a fixed type list. Do not reject an applicable export or change its source. | `TestConformance_RoundTripEachType` inventories types from the spec. `TestADR3WritableSettings` exercises writable settings and other paths without the standard collection and item pair. Check fetch, apply, fetch: equal canonical exports, zero creates and zero failures on the source. |
| Preserve writable fields and relationships in mixed selections, even when other objects were not exported. | `TestConformance_RoundTripSubsets` uses a pre-populated destination. `TestADR3MixedSubsetsOnEmptyServer` supplies dependencies explicitly and compares resources, relationship identities and payloads against a fresh server with different IDs. |
| Recreate the selection on an empty destination and verify it by reading it back. | `TestConformance_ExportAppliesToEmptyServer` and `TestLive_ExportAppliesToEmptyRealm`. `TestLive_ExportMatchesItsRealm` and `TestLive_YAMLExportRoundTrip` also check source replay. |
| Remove only server-managed data, with explicit rules for read-only and write-only fields. | `TestConformance_CanonicalExportKeepsListOrder`, `TestConformance_ReferenceFieldsAreExportedByName`, `TestConformance_WriteOnlyValueGivesWarning` and `TestAuditFederatedIdentityExportAndReplay`. |

The [per-type test](../../pkg/manifest/conformance_roundtrip_each_type_test.go)
prints the paths and the test or exclusion reason for every contract. **29
types had a direct replay test per version**: 14 collection types, the
realm, 12 setting types in 13 cases (policy and permission share a read
schema), an execution and its linked configuration.

| Contract disposition | 26.6.2 | 26.7.4 |
| --- | ---: | ---: |
| Direct replay | 29 | 29 |
| Read only: no create or update for this representation | 36 | 37 |
| No GET representation | 4 | 4 |
| Relationship views tested as links, not independent objects | 2 | 2 |
| Certificate generation, global action result or credential reset/rotation | 3 | 3 |
| Policy POST paired with the `abstractpolicy` read schema, already tested above | 1 | 1 |
| Total contracts | 75 | 76 |

- `TestADR3ExecutionReplay` used the flow alias to enumerate executions and
  the destination flow ID to create an execution. `TestADR3ExecutionConfigRoundTrip`
  and `TestADR3ExecutionConfigWithoutAlias` followed the execution’s configuration
  ID, then created and updated the configuration under different destination IDs.
- The [pre-populated matrix](../../pkg/manifest/conformance_roundtrip_subsets_test.go)
  checked all 11 single types and 55 pairs, including the requested types and
  expected seeded links. It fetched the source again and compared the canonical
  resources and links on both sides.
- The [empty-target matrix](../../pkg/manifest/adr_roundtrip_test.go) ran the
  same 66 selections with explicit prerequisites (61 distinct expanded type
  sets) and six fixed cases. That makes 72 cases and 63 distinct sets. It
  loaded the serialized JSON before apply and verified zero repeat writes.
- `TestADR3AllRelationshipKinds` checked the method, named path and payload of
  every seeded kind and replayed the links under new IDs.
- Both live destinations matched 128 resources and 120 relationships. The
  previously absent realm had 249 unchanged results and zero writes on the
  second apply. This was a fresh realm, not a second installation.

## [ADR 0004: Object coverage](0004-full-spec-object-coverage.md) · Issue 0035

| Requirement | Check |
| --- | --- |
| Every spec resource has a contract. No fixed resource list or silent omission. | `TestConformance_EverySpecResourceHasAContract` derives the inventory from raw paths, methods and schemas. List missing contracts with their cause and fail. Report action-only paths separately. |
| Discover, fetch and apply a new type with no parent or child, without changing code or the registry. | `TestADR0004IndependentResource` adds a standalone collection to a copy of the input and checks discovery, create and fetch on a fake server. |
| Handle each requested operation or say why it is unsupported. | `TestADR0004UnsupportedOperationsAreReported`, `TestConformance_TypeWithoutListIsReported` and `TestConformance_ReadOnlyTypeIsSkipped`. |

The [independent inventory](../../pkg/kcapi/conformance_contract_coverage_test.go)
reported **zero missing contracts** in both inputs: 75 and 76 resource
contracts respectively. Each spec also had 42 actions with operation contracts.
`TestADR0004ClientDepthAuthorizationCollections` covered both authorization
collections. `TestADR0003FilteredUserDepthDoesNotRelistUsers` checked that
the depth fetch did not read all users again.

Live reads are separate from contract coverage:

- `TestLive_EveryCollectionTypeIsFetchable` probed 69 types. Of those, 48
  had no reported failures and four returned partial results. The probe
  recorded 96 unavailable reads, one HTTP 403 (`globalrequestresult`) and
  one HTTP 400 (`requiredactionconfig`). These are **not successful reads**.
  Counts of requests and types differ: one type can have several parents
  or none, in which case there may be no child request.
- `TestLive_FetchCostOfLargeRealm` made 185 GETs in 23 seconds on the
  disposable `master` realm: 117 resources, 90 relationships, 22 unavailable
  reads and zero failed required reads. The unavailable reads were four
  organization requests and six each for policy, resource and scope on
  clients without authorization services enabled. This is not a production
  load measurement.

## [ADR 0005: Relationships and registry](0005-deduced-relationships-from-admin-guide.md) · Issue 0036

| Requirement | Check |
| --- | --- |
| Each relationship in the guide inventory maps to a kind or a field rule. Each active entry has a matching path or field. | `TestConformance_AdminGuideRelationshipsHaveRegistryKinds` checks the guide sections and matching methods in both directions. `TestADRGuideFieldEvidence` and `TestFieldRules_AgreeWithBundledSpec` check field evidence. |
| Use the spec directly when it defines the link. Do not invent a link, or activate an entry when its operation or field is absent. | `TestADRGuideOnlyOperations`, `TestADRRelationshipRequiresWrite` and `TestFieldRules_SkippedWhenSpecHasNoSuchField`. Report read, write and delete support separately per spec. |
| Allow entries to be changed or disabled by file, independently for each spec. | `TestADRRelationshipOverrides`, `TestADRFieldOverrides`, `TestFieldRules_OverrideFileDisablesAndAdds` and `TestConformance_TwoClientsKeepTheirOwnOverrides`. |
| No tables of Keycloak knowledge outside the registry. | `TestConformance_NoKeycloakVocabularyOutsideRegistry` and the request checks in ADR 0001 inspect source. `TestLive_RelationshipKindsMatchDirectReads` compares direct reads and seeded paths and payloads, not the entire guide. |

The [guide inventory](../../pkg/kcapi/conformance_model_relationships_test.go)
checked 23 kinds. The [canonical link test](../../pkg/manifest/adr_links_test.go)
seeded and replayed every active kind. Neither spec declares a DELETE for
organization group children. The older spec lacks the two organization
group role mappings.

| Spec | Read and write | DELETE | Seeded canonical links |
| --- | ---: | ---: | ---: |
| 26.6.2 | 21 | 20 | 21 |
| 26.7.4 | 23 | 22 | 23 |

The [field inventory](../../pkg/kcapi/adr_relationships_test.go) checked 20
relationship fields and parent rules per spec. The override tests checked
47 field rules and replacement of all active routes. `TestADRExecutionConfigReference`
checked the configuration ID rule. `TestADRDeleteOnlyParametersFollowSpec`
checked renamed DELETE parameters. `TestEdgesInferredFromSpec` and
`TestADRNavigationWithoutGuideKinds` distinguished a navigable resource from
a membership operation. `TestADR5UnorderedRuleRequiresItsConditionField`
checked that an inactive rule did not change the export. The live probe
checked paths and payloads of 10 seeded relationships, not every kind.

The [administration guide](../keycloak-admin.md) is prose. The following
limits apply to the inventory:

- The [policy examples](../keycloak-admin.md#user-policy)
  show `policy/user`, `policy/group`, `policy/role` and `permission/scope`.
  Neither spec declares those four typed POST paths. A generic policy body
  does not authorize an extra endpoint or a typed link in provider data.
- A [client policy](../keycloak-admin.md#_client_policy_policy) stores profile
  names in `ClientPolicyRepresentation.profiles[]` as part of the aggregate.
  These names are not separate membership operations.
- The schema declares `authenticationFlowBindingOverrides` as a string map.
  The [flow selection section](../keycloak-admin.md#_client-policy-auth-flow)
  gives context, not a declaration of this field or its target. The test
  checks the schema. It does not establish an explicit guide statement
  about this target.
