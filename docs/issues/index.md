---
type: Index
title: Issues
description: Open project issues and the tests that prove completed work.
tags: [issue, index]
timestamp: 2026-12-20T00:00:00Z
---

# Issues

Issues track units of work: features, bugs, tasks, and chores. They
describe *what* needs to happen; ADRs describe *why* things are the way
they are. When an issue and an ADR disagree, the ADR wins.

## Open

The next issue number is `0032`. The audit numbers refer to the review of
`738def5`. Start with [ISSUE 0026](0026-enforce-a-shared-2-gib-test-memory-limit.md)
before running tests. Use only the [contained test task](../../README.md#development).

| Issue | Audit | Title | Priority |
| --- | ---: | --- | --- |
| [0012](0012-keep-existing-access-when-a-replacement-fails.md) | 1 | Keep existing access when a replacement fails | critical |
| [0013](0013-honor-explicit-relationship-deletes-during-reconciliation.md) | 2 | Honor explicit relationship deletes during reconciliation | critical |
| [0014](0014-keep-client-secrets-out-of-comparison-reports.md) | 3 | Keep client secrets out of comparison reports | critical |
| [0015](0015-propagate-collection-lookup-failures.md) | 4 | Propagate collection lookup failures | high |
| [0016](0016-preserve-federated-login-account-data-on-export.md) | 5 | Preserve federated login account data on export | high |
| [0017](0017-preserve-client-flow-overrides-in-subset-exports.md) | 6 | Preserve client flow overrides in subset exports | high |
| [0018](0018-keep-empty-resource-selections-empty.md) | 7 | Keep empty resource selections empty | high |
| [0019](0019-reject-incomplete-comparisons.md) | 8 | Reject incomplete comparisons | high |
| [0020](0020-limit-volatile-field-overrides-to-their-resource-type.md) | 9 | Limit volatile field overrides to their resource type | high |
| [0021](0021-preserve-caller-input-during-dry-run.md) | 10 | Preserve caller input during dry run | high |
| [0022](0022-show-all-planned-relationship-removals-in-dry-run.md) | 11 | Show all planned relationship removals in dry run | high |
| [0023](0023-save-renewed-token-pairs-together.md) | 12 | Save renewed token pairs together | high |
| [0024](0024-reject-redirected-writes-that-do-not-update-keycloak.md) | 13 | Reject redirected writes that do not update Keycloak | high |
| [0025](0025-generate-complete-manifests-without-damaging-existing-files.md) | 14 | Generate complete manifests without damaging existing files | high |
| [0026](0026-enforce-a-shared-2-gib-test-memory-limit.md) | 15 | Enforce a shared 2 GiB test memory limit | critical |
| [0027](0027-compare-ordered-lists-and-count-duplicate-resources.md) | 16 | Compare ordered lists and count duplicate resources | medium |
| [0028](0028-read-all-pages-of-graph-neighbors.md) | 17 | Read all pages of graph neighbors | medium |
| [0029](0029-keep-one-spec-snapshot-for-each-request.md) | 18 | Keep one spec snapshot for each request | medium |
| [0030](0030-verify-live-conformance-against-the-returned-state.md) | 19 | Verify live conformance against the returned state | medium |
| [0031](0031-reuse-contract-and-identity-caches.md) | 20 | Reuse contract and identity caches | low |

## In Progress

*No issues in progress.*

## Done

A done issue is deleted when a test in the repository proves it. The file is in
the git history. Never reuse the numbers below.

| Issue | Title | Test that proves it |
| --- | --- | --- |
| 0001 | Full-representation collection fetch | `TestFetchFullRepresentationSendsBriefRepresentationFalse` |
| 0002 | Org-scoped groups | `TestFetchChildrenWalksOrgGroupHierarchy` |
| 0003 | Parent-scoped collection fetch in the public API | `TestFetchChildrenReturnsOneClientRoleCollection` |
| 0004 | Client role mapping kinds never match the spec path | `TestClientRoleMappingKindsDiscovered` |
| 0005 | Same-type parent binding | `TestApplyNestedRealmGroupStripsParentBindingFromBody` |
| 0006 | Org-scoped group deep nesting | `TestFetchChildrenWalksOrgGroupHierarchy`, `TestOrgChildrenCreateNestsUnderChild` |
| 0007 | Org group membership deep nesting | `TestFetchChildrenReadsOrgGroupMembers`, `TestApplySkipsReadOnlyMember` |
| 0008 | Org group relationship kinds are built-in | `TestBuiltinOrgGroupKinds` |
| 0009 | Realm cascade stops above grandchildren | `TestFetchDepthRealmCascadeReachesIdentityProviderMappers`, `TestFetchDepthRealmCascadeReachesClientRoles` |
| 0010 | Organization apply drops attributes | `TestFetchOrganizationAlwaysRequestsFullRepresentation` |
| 0011 | Apply does not clear a collection field | `TestApplyGroupUpdateClearsAttributes`, `TestApplyGroupCreateSendsExplicitEmptyAttributes` |

## Conventions

* [Issue Conventions](issues-conventions.md) - Numbering, header fields, body sections, and lifecycle rules
* [Issue Template](TEMPLATE.md) - Copy-and-fill template for new issues
