---
type: Index
title: Issues
description: Open project issues and the tests that prove completed work.
tags: [issue, index]
timestamp: 2026-12-21T00:00:00Z
---

# Issues

Issues track units of work: features, bugs, tasks, and chores. They
describe *what* needs to happen; ADRs describe *why* things are the way
they are. When an issue and an ADR disagree, the ADR wins.

## Open

- [0039 Reassess seven audit observations](0039-reassess-seven-audit-observations.md)

## In Progress

None.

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
| 0041 | Stop writes after failed object lookups | `TestAudit0041FailedObjectLookups` |
| 0042 | Limit ID replacement to declared references | `TestAudit0042OnlyDeclaredReferences`, `TestAudit0042RoleMappingNameCollisions` |
| 0043 | Stop batch writes at the first failure | `TestAudit0043StopBatchWritesAtFirstFailure` |
| 0044 | Honor explicit cancellation during manifest writes | `TestAudit0044ReconcileMembershipGetCancellation`, `TestAudit0044ApplyCancellation`, `TestAudit0044QueuedApplyCancellation` |
| 0045 | Verify relationship reads and conflicts before reporting success | `TestAudit0045VerifyMembershipBeforeSuccess` |
| 0046 | Keep directory exports complete and free of stale manifests | `TestAudit0046ForcedDirectoryExportPreservesFileMode`, `TestAudit0046ForcedSmallerExportThroughDirectorySymlink`, `TestAudit0046DirectoryExportIsCompleteAndFreeOfStaleManifests` |
| 0047 | Preserve unrelated settings when saving tokens | `TestAudit0047PreserveUnrelatedSettingsWhenSavingTokens` |
| 0048 | Keep same-name roles from different parents | `TestAudit0048SameNameRolesKeepTheirParents` |
| 0049 | Preserve user keys that match write-only field names | `TestAudit0049UserKeysNamedLikeWriteOnlyFieldsSurvive` |
| 0050 | Resolve missing parent and field references in subset exports | `TestAudit0050SubsetExportsResolveParentAndFieldReferences` |
| 0051 | Filter relationship owners without filtering their targets | `TestAudit0051FilterRelationshipOwners` |
| 0052 | Scope reference discovery by realm and avoid repeated reads | `TestAudit0052ScopeReferenceDiscoveryByRealm` |
| 0053 | Validate upload report output before writing to Keycloak | `TestAudit0053UploadReportPreflight`, `TestAudit0053UploadReport` |
| 0054 | Prevent unintended file replacement and report close errors | `TestAudit0054FilePublication`, `TestAudit0054CloseReporting`, `TestAudit0054DirectoryPublication`, `TestAudit0054ConcurrentDirectoryExports`, `TestAudit0054DirectoryPublicationAcrossProcesses` |
| 0055 | Validate deferred realm settings and ambiguous links before preview | `TestAudit0055DeferredRealmSettingsAndAmbiguousLinksFailBeforePreview` |
| 0056 | Accept fetched relationship bodies in MCP apply | `TestAudit0056AcceptFetchedRelationshipBodiesInMCPApply` |
| 0057 | Return partial MCP results with an error indication | `TestAudit0057ReturnPartialMCPResultsWithErrorIndication` |
| 0058 | Reject malformed or oversized API responses | `TestAudit0058APIResponses`, `TestAudit0058RawJSONResponses`, `TestAudit0058ApplyRejectsOversizedLookups` |
| 0059 | Propagate parent lookup failures during fetch | `TestAudit0059FetchParentLookup` |
| 0060 | Apply the request timeout to automatic token requests | `TestAudit0060ApplyRequestTimeoutToAutomaticTokenRequests`, `TestAudit0060AutomaticTokenRequestDeadlines` |
| 0061 | Keep relationships of retained objects in the delete plan | `TestAudit0061RetainedRelationshipDeletes` |
| 0062 | Resolve updates for named authorization collections | `TestAudit0062NamedCollectionItemPUT`, `TestAudit0062NamedAuthorizationCollectionUpdates` |
| 0063 | Respect cancellation and token rotation while waiting for renewal | `TestAudit0063RespectCancellationAndTokenRotationWhileWaitingForRenewal`, `TestAudit0063RenewedFilePairScope`, `TestAudit0063RenewedProcessPairScope` |
| 0064 | Give each HTTP request its own timeout | `TestAudit0064RequestTimeout`, `TestAudit0064LinkedReadTimeout` |
| 0065 | Keep generated realm and relationship files together | `TestAudit0065GeneratedCredentialsStayOwnerOnly`, `TestAudit0065GeneratePair` |
| 0066 | Gate container publication on release checks | `TestAudit0066ReleasePublicationGate` |
| 0067 | Reject live filters that match no subtest | `TestAudit0067LiveResults` |
| 0068 | Exclude lookup objects from relationship-only comparisons | `TestADR0068RelationshipOnlyCompare` |
| 0069 | Compare complete objects in their declared parent scope | `TestAudit0069CompareDeclaredScope` |
| 0070 | Select the correct realm for comparison input | `TestAudit0070SelectRealmForComparisonInput` |
| 0071 | Match overlapping duplicate resources without order bias | `TestAudit0071CompareOverlappingDuplicates` |
| 0072 | Distinguish empty exports from missing upload inputs | `TestAudit0072EmptyExportReplay` |
| 0073 | Load optional environment files independently | `TestAudit0073OptionalEnvironmentFilesLoadIndependently`, `TestAudit0073InvalidEnvironmentFileIsReportedSafely` |
| 0074 | Bound remote specification downloads | `TestAudit0074RemoteSpecDownloads` |
| 0075 | Limit reconciliation reads to requested relationships | `TestAudit0075ReconcileReadsOnlyRequestedRelationships` |
| 0076 | Honor standalone relationship selectors | `TestAudit0076StandaloneRelationshipSelectors` |
| 0077 | Avoid repeated full scans for parent and membership names | `TestAudit0077ParentAndMembershipNameWork`, `TestAudit0077MembershipPaths` |
| 0078 | Publish one specification to all MCP tools | `TestAudit0078SpecSameVersion`, `TestAudit0078CustomBuilderStartupKeepsOneSpecification`, `TestAudit0078CustomBuilderReloadKeepsOneSpecification`, `TestAudit0078PublishOneSpecificationToAllMCPTools` |
| 0079 | Use the same request checks before and during invocation | `TestAudit0079PreflightMatchesInvocation` |
| 0080 | Enforce declared constraints on supplied request values | `TestAudit0080DeclaredConstraintsOnSuppliedValues` |
| 0081 | Preserve response bytes and invocation errors | `TestAudit0081InvokePreservesResponseBytesAndErrors`, `TestAudit0081KcInvokePreservesResponseTextAndErrors` |
| 0082 | Preserve password bytes and identify rejected logins | `TestAudit0082AutomaticPasswordGrant` |
| 0083 | Set the expiry of client credentials tokens | `TestAudit0083ClientCredentialsTokenExpiry` |
| 0084 | Propagate table flush failures and print the summary first | `TestAudit0084TableFlushFailuresAndSummaryFirst` |
| 0085 | Allow invocation of verbs declared in an extended spec | `TestAudit0085InvokeAcceptsVerbsDeclaredInExtendedSpec` |
| 0086 | Run the version command without a specification | `TestAudit0086SpecIsRequiredOnlyByCommandsThatUseIt` |
| 0087 | Report only generated realm settings | `TestAudit0087RealmSettingCounts` |
| 0088 | Reuse the loaded specification during generation | `TestAudit0088GenerateUsesLoadedSpec` |
| 0089 | Avoid restarting filename suffix searches | `TestAudit0089RoleFilenameSuffixes` |

### Audit of 2026-12-21

The repository audit used source `1687f8f` and issue baseline `1595d20`. It found 49 units of work
after combining overlapping reports. These issues do not identify the seven historical
observations in issue 0039, which stays open. The source links refer to the audited revision.
Five issues also cite earlier diagnostics.

Open Code Review ran in delegation mode for `01cfe56..1687f8f`. It selected
four modified files, reviewed all four and skipped none (100% of selected
files). It excluded 19 files: 13 by extension and six test files by path.
The review of [the runner](../../ci/main.go#L110-L133) found issue 0067.
The [task help](../../mise-tasks/ci/test.sh#L1-L3) lists both live suites.
The [field rules](../../pkg/kcapi/identity.go#L61-L78) and [normalization](../../pkg/kcapi/knowledge.go#L240-L264)
now omit generated user profile metadata and keep client IDs that match
server-managed field names. Issue 0049 concerns a separate write-only filter.

All five gates passed: `unit`, `adr`, `race` and live runs on Keycloak 26.6.2 and 26.7.1.
Commit `268ecbe` closed issues 0041–0089. Each issue file at that commit
lists the commits that fixed it.
The [evidence record](../aegis/work/2026-12-21-audit-fixes/90-evidence.md) lists the tests for each issue, the
results and the memory peaks. The [work record](../aegis/work/2026-12-21-audit-fixes/10-intent.md) lists the owner groups.

The next issue number is `0090`.

## Conventions

* [Issue Conventions](issues-conventions.md) - Numbering, header fields, body sections, and lifecycle rules
* [Issue Template](TEMPLATE.md) - Copy-and-fill template for new issues
