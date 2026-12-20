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

- [0039 Reassess seven audit observations](0039-reassess-seven-audit-observations.md)

## In Progress

*No issues in progress.*

The next issue number is `0041`.

## Done

A done issue is deleted when a test in the repository proves it. The file is in
the git history. Never reuse the numbers below.

Commit `04414f6` fixed issues 0012–0031 from the audit of `738def5`.
The [contained test task](../../README.md#development) passed vet, 10 unit
test packages, 24 race checks and 11 live tests. No live test was skipped.

Commit `928cd3b` closed issues 0032–0036. The [ADR conformance report](../adr/conformance-2026-12-20.md)
lists the checks for each decision, the two offline specs, the live server
and the limits of the evidence.

Commit `6b503de` closed issues 0037, 0038 and 0040. The [verification report](../adr/followups-2026-12-20.md)
records both live runs, the HTTP 400 and 403 controls and all 165 triples
on both offline specs. Issue 0039 remains open because the original audit
did not name the seven omissions.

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
| 0012 | Keep existing access when a replacement fails | `TestAuditReconcileFailedAddition`, `TestAuditReconcileOrganizationMembers` |
| 0013 | Honor explicit relationship deletes during reconciliation | `TestAuditReconcileExplicitDelete`, `TestAuditReconcileOrganizationMembers` |
| 0014 | Keep client secrets out of comparison reports | `TestAuditClientSecretIsWriteOnly` |
| 0015 | Propagate collection lookup failures | `TestAuditCollectionLookup`, `TestConformance_DeleteTwice` |
| 0016 | Preserve federated login account data on export | `TestAuditFederatedIdentityExportAndReplay` |
| 0017 | Preserve client flow overrides in subset exports | `TestAuditClientOnlyFlowBinding` |
| 0018 | Keep empty resource selections empty | `TestAuditEmptyUserSelectionSkipsMemberships` |
| 0019 | Reject incomplete comparisons | `TestAuditCompareRejectsFailedMembershipRead` |
| 0020 | Limit volatile field overrides to their resource type | `TestAuditClientOverrideDoesNotHideRoleUpdate`, `TestAuditRemoveVolatileOnlyForClient`, `TestAuditDisplayOverridePreservesIDStripping`, `TestAuditRealmDefaultRoleUsesRoleFields` |
| 0021 | Preserve caller input during dry run | `TestAuditDryRunPreservesInput` |
| 0022 | Show all planned relationship removals in dry run | `TestAuditReconcilePreviewByName` |
| 0023 | Save renewed token pairs together | `TestAuditConcurrentTokenRenewal`, `TestAuditAdminTokenRejectsPartialPair` |
| 0024 | Reject redirected writes that do not update Keycloak | `TestAuditInvokeRejectsRedirectedWrite`, `TestAuditApplyRejectsRedirectedWrite` |
| 0025 | Generate complete manifests without damaging existing files | `TestAuditGenerate` |
| 0026 | Enforce a shared 2 GiB test memory limit | `ci:test unit`, `ci:test race`, `ci:test e2e` |
| 0027 | Compare ordered lists and count duplicate resources | `TestAuditCompareUsesRegistryListOrder`, `TestAuditComparePartialUnorderedList`, `TestAuditCompareReportsExtraCopy` |
| 0028 | Read all pages of graph neighbors | `TestAuditNeighborsReadsEveryPage` |
| 0029 | Keep one spec snapshot for each request | `TestAuditMCPListPinsCheckedOperationAcrossReload` |
| 0030 | Verify live conformance against the returned state | `TestLiveCostUnavailable`, `TestLive_FetchCostOfLargeRealm`, `TestLive_RelationshipKindsMatchDirectReads`, `TestLive_EveryRealmGetOperationInvokes` |
| 0031 | Reuse contract and identity caches | `TestAuditValidateResourcesBuildsOneCatalog`, `TestAuditConcurrentServiceIdentity` (`-race`) |
| 0032 | Prove dynamic API access | `TestConformance_EveryOperationIsReachable`, `TestADR0001DeclaredVerbs`, `TestADR0001NewOperation`, `TestADR0001RequestLiterals` |
| 0033 | Prove idempotent apply and explicit deletion | `TestConformance_ApplyTwiceIsIdempotent`, `TestLive_ApplyTwiceAndRoundTrip`, `TestLive_OmittedObjectStaysAndDeleteIsExplicit`, `TestADRStoredAndOmittedZeroValues`, `TestADRWriteOnlyReplayAndRotation` |
| 0034 | Prove export and import round trips | `TestConformance_RoundTripEachType`, `TestConformance_RoundTripSubsets`, `TestADR3MixedSubsetsOnEmptyServer`, `TestADR3ExecutionReplay`, `TestADR3ExecutionConfigRoundTrip`, `TestADR3WritableSettings`, `TestADR3AllRelationshipKinds` |
| 0035 | Prove full resource contract coverage | `TestConformance_EverySpecResourceHasAContract`, `TestADR0004IndependentResource`, `TestADR0004UnsupportedOperationsAreReported`, `TestADR0004ClientDepthAuthorizationCollections` |
| 0036 | Prove relationship registry coverage | `TestConformance_AdminGuideRelationshipsHaveRegistryKinds`, `TestADRGuideFieldEvidence`, `TestADRNavigationWithoutGuideKinds`, `TestADRRelationshipOverrides`, `TestADRFieldOverrides`, `TestADRDeleteOnlyParametersFollowSpec`, `TestConformance_NoKeycloakVocabularyOutsideRegistry` |
| 0037 | Verify a second live Keycloak version | `TestLive_ServerVersion`, `TestLive_ApplyTwiceAndRoundTrip`, `TestLive_ExportAppliesToEmptyRealm`, `TestLive_YAMLExportRoundTrip`, `TestADRUserProfileMetadata` |
| 0038 | Investigate live collection errors | `TestLive_EveryCollectionTypeIsFetchable` |
| 0040 | Verify mixed resource triples | `TestConformance_RoundTripSubsets`, `TestADR3MixedSubsetsOnEmptyServer` |

## Conventions

* [Issue Conventions](issues-conventions.md) - Numbering, header fields, body sections, and lifecycle rules
* [Issue Template](TEMPLATE.md) - Copy-and-fill template for new issues
