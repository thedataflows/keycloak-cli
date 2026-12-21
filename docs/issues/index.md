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

### Audit of 2026-12-21

The repository audit of `1687f8f` found 49 units of work after combining
overlapping reports. These issues do not identify the seven historical
observations in issue 0039. The source links refer to the audited revision.
Five issues also cite earlier diagnostics. No new Go or live tests ran.

Open Code Review ran in delegation mode for `01cfe56..1687f8f`. It selected
four modified files, reviewed all four and skipped none (100% of selected
files). It excluded 13 files by extension and six test files by path.
The review of [the runner](../../ci/main.go#L110-L133) found issue 0067.
The [task help](../../mise-tasks/ci/test.sh#L1-L3) lists both live suites.
The [field rules](../../pkg/kcapi/identity.go#L61-L78) and [normalization](../../pkg/kcapi/knowledge.go#L240-L264)
now omit generated user profile metadata and keep client IDs that match
server-managed field names. Issue 0049 concerns a separate write-only filter.

The table lists only the open issues of this audit. The issues in progress are in [the next section](#in-progress), not in the table.

| Issue | Priority | Evidence |
| --- | --- | --- |
| [0042 Limit ID replacement to declared references](0042-limit-id-replacement-to-declared-references.md) | high | Source review |
| [0043 Stop batch writes at the first failure](0043-stop-batch-writes-at-the-first-failure.md) | high | Source review |
| [0044 Honor explicit cancellation during manifest writes](0044-honor-explicit-cancellation-during-manifest-writes.md) | high | Source review |
| [0045 Verify relationship reads and conflicts before reporting success](0045-verify-relationship-reads-and-conflicts-before-reporting-success.md) | high | Source review |
| [0049 Preserve user keys that match write-only field names](0049-preserve-user-keys-that-match-write-only-field-names.md) | high | Source review |
| [0050 Resolve missing parent and field references in subset exports](0050-resolve-missing-parent-and-field-references-in-subset-exports.md) | high | Source review |
| [0051 Filter relationship owners without filtering their targets](0051-filter-relationship-owners-without-filtering-their-targets.md) | high | Source review |
| [0052 Scope reference discovery by realm and avoid repeated reads](0052-scope-reference-discovery-by-realm-and-avoid-repeated-reads.md) | high | Source review |
| [0053 Validate upload report output before writing to Keycloak](0053-validate-upload-report-output-before-writing-to-keycloak.md) | high | Source and prior diagnostics |
| [0054 Prevent unintended file replacement and report close errors](0054-prevent-unintended-file-replacement-and-report-close-errors.md) | high | Source review |
| [0055 Validate deferred realm settings and ambiguous links before preview](0055-validate-deferred-realm-settings-and-ambiguous-links-before-preview.md) | high | Source review |
| [0057 Return partial MCP results with an error indication](0057-return-partial-mcp-results-with-an-error-indication.md) | high | Source review |
| [0059 Propagate parent lookup failures during fetch](0059-propagate-parent-lookup-failures-during-fetch.md) | high | Source review |
| [0060 Apply the request timeout to automatic token requests](0060-apply-the-request-timeout-to-automatic-token-requests.md) | high | Source and prior diagnostics |
| [0061 Keep relationships of retained objects in the delete plan](0061-keep-relationships-of-retained-objects-in-the-delete-plan.md) | high | Source review |
| [0062 Resolve updates for named authorization collections](0062-resolve-updates-for-named-authorization-collections.md) | high | Source review |
| [0063 Respect cancellation and token rotation while waiting for renewal](0063-respect-cancellation-and-token-rotation-while-waiting-for-renewal.md) | high | Source review |
| [0064 Give each HTTP request its own timeout](0064-give-each-http-request-its-own-timeout.md) | high | Source review |
| [0065 Keep generated realm and relationship files together](0065-keep-generated-realm-and-relationship-files-together.md) | high | Source review |
| [0066 Gate container publication on release checks](0066-gate-container-publication-on-release-checks.md) | high | Source review |
| [0068 Exclude lookup objects from relationship-only comparisons](0068-exclude-lookup-objects-from-relationship-only-comparisons.md) | medium | Source and prior diagnostics |
| [0069 Compare complete objects in their declared parent scope](0069-compare-complete-objects-in-their-declared-parent-scope.md) | medium | Source review |
| [0070 Select the correct realm for comparison input](0070-select-the-correct-realm-for-comparison-input.md) | medium | Source review |
| [0071 Match overlapping duplicate resources without order bias](0071-match-overlapping-duplicate-resources-without-order-bias.md) | medium | Source review |
| [0072 Distinguish empty exports from missing upload inputs](0072-distinguish-empty-exports-from-missing-upload-inputs.md) | medium | Source and prior diagnostics |
| [0073 Load optional environment files independently](0073-load-optional-environment-files-independently.md) | medium | Source review |
| [0074 Bound remote specification downloads](0074-bound-remote-specification-downloads.md) | medium | Source review |
| [0075 Limit reconciliation reads to requested relationships](0075-limit-reconciliation-reads-to-requested-relationships.md) | medium | Source review |
| [0076 Honor standalone relationship selectors](0076-honor-standalone-relationship-selectors.md) | medium | Source review |
| [0077 Avoid repeated full scans for parent and membership names](0077-avoid-repeated-full-scans-for-parent-and-membership-names.md) | medium | Source review |
| [0078 Publish one specification to all MCP tools](0078-publish-one-specification-to-all-mcp-tools.md) | medium | Source review |
| [0079 Use the same request checks before and during invocation](0079-use-the-same-request-checks-before-and-during-invocation.md) | medium | Source review |
| [0080 Enforce declared constraints on supplied request values](0080-enforce-declared-constraints-on-supplied-request-values.md) | medium | Source review |
| [0081 Preserve response bytes and invocation errors](0081-preserve-response-bytes-and-invocation-errors.md) | medium | Source review |
| [0082 Preserve password bytes and identify rejected logins](0082-preserve-password-bytes-and-identify-rejected-logins.md) | medium | Source review |
| [0083 Set the expiry of client credentials tokens](0083-set-the-expiry-of-client-credentials-tokens.md) | medium | Source review |
| [0084 Propagate table flush failures and print the summary first](0084-propagate-table-flush-failures-and-print-the-summary-first.md) | medium | Source review |
| [0085 Allow invocation of verbs declared in an extended spec](0085-allow-invocation-of-verbs-declared-in-an-extended-spec.md) | medium | Source review |
| [0086 Run the version command without a specification](0086-run-the-version-command-without-a-specification.md) | medium | Source review |
| [0087 Report only generated realm settings](0087-report-only-generated-realm-settings.md) | medium | Source review |
| [0088 Reuse the loaded specification during generation](0088-reuse-the-loaded-specification-during-generation.md) | low | Source review |
| [0089 Avoid restarting filename suffix searches](0089-avoid-restarting-filename-suffix-searches.md) | low | Source review |

## In Progress

The [work record](../aegis/work/2026-12-21-audit-fixes/10-intent.md) lists the owner groups and the batches. Batch 1 and issue 0067 are in progress. The tests run before the fixes.

- [0041 Stop writes after failed object lookups](0041-stop-writes-after-failed-object-lookups.md) (high), assignee `lead`
- [0046 Keep directory exports complete and free of stale manifests](0046-keep-directory-exports-complete-and-free-of-stale-manifests.md) (high), assignee `lead`
- [0047 Preserve unrelated settings when saving tokens](0047-preserve-unrelated-settings-when-saving-tokens.md) (high), assignee `lead`
- [0048 Keep same-name roles from different parents](0048-keep-same-name-roles-from-different-parents.md) (high), assignee `lead`
- [0056 Accept fetched relationship bodies in MCP apply](0056-accept-fetched-relationship-bodies-in-mcp-apply.md) (high), assignee `lead`
- [0058 Reject malformed or oversized API responses](0058-reject-malformed-or-oversized-api-responses.md) (high), assignee `lead`
- [0067 Reject live filters that match no subtest](0067-reject-live-filters-that-match-no-subtest.md) (medium), assignee `lead`

The next issue number is `0090`.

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
