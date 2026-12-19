# Issues

Issues track units of work: features, bugs, tasks, and chores. They
describe *what* needs to happen; ADRs describe *why* things are the way
they are. When an issue and an ADR disagree, the ADR wins.

## Open

*No open issues.*

## In Progress

*No issues in progress.*

## Done

A done issue is deleted when a test in the repository proves it. The file is in
the git history. The numbers below are used and are never used again. The next
number is `0012`.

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
