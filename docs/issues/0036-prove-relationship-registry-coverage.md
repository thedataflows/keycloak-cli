---
type: Issue
title: "ISSUE 0036: Prove relationship registry coverage"
description: "Verify the relationship registry against the administration guide and the supplied spec."
tags: [issue, conformance, relationships]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0036: Prove relationship registry coverage

- **Type**: task
- **Status**: done
- **Priority**: high
- **Labels**: [conformance, relationships]
- **Assignee**: guide-proof
- **Related**: [ADR 0005](../adr/0005-deduced-relationships-from-admin-guide.md)
- **Related code**: [`pkg/kcapi/conformance_model_relationships_test.go`](../../pkg/kcapi/conformance_model_relationships_test.go)
- **Closing commits**: `928cd3b`

## Summary

Verify the relationship registry against the administration guide and the supplied spec.

## Details

Run the offline checks with the Keycloak 26.6.2 and 26.7.4 specs.
Map relationships in the [administration guide](../keycloak-admin.md) to registry kinds or field reference rules. Distinguish relationships available directly from the spec from those that require guide knowledge.

## Acceptance Criteria

- [x] For each relationship in the guide, a test identifies the corresponding kind or field rule. Each entry used by the library matches a path or field in the supplied spec.
- [x] Tests distinguish relationships read directly from the spec from those that require a registry entry. Unsupported entries are not used.
- [x] Tests change and disable entries through the applicable relationship and field override files and verify the resulting library behavior.
- [x] A source check finds no table of Keycloak knowledge outside the registry in `pkg/kcapi`.

## Out of Scope

- Introducing relationships that neither the guide nor the supplied spec defines.

## Notes

The documented inventory covered 23 kinds, of which 21 and 23 were active respectively. The checks covered 20 relationship fields and parent rules and 47 override rules per spec. The report distinguishes unsupported routes and schema-only evidence from guide statements.

Tests: `TestConformance_AdminGuideRelationshipsHaveRegistryKinds`, `TestADRGuideFieldEvidence`, `TestADRNavigationWithoutGuideKinds`, `TestADRRelationshipOverrides`, `TestADRFieldOverrides`, `TestADRDeleteOnlyParametersFollowSpec`, `TestConformance_NoKeycloakVocabularyOutsideRegistry`.

See the [ADR conformance report](../adr/conformance-2026-12-20.md) for the commands, results and limits.
