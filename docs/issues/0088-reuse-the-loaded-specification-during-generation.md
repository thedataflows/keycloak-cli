---
type: Issue
title: Reuse the loaded specification during generation
description: "Generation reads and builds the OpenAPI model twice. The output and summary can use different versions."
tags: [issue, audit, generate]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0088: Reuse the loaded specification during generation

- **Type**: task
- **Status**: in-progress
- **Priority**: low
- **Labels**: [audit, generate]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#generate)
- **Related code**: [`pkg/realmgen/internal/service.go:55–83`](../../pkg/realmgen/internal/service.go#L55-L83), [`pkg/realmgen/internal/generator.go:29–39`](../../pkg/realmgen/internal/generator.go#L29-L39), [`pkg/realmgen/internal/service_test.go:19–41`](../../pkg/realmgen/internal/service_test.go#L19-L41)
- **Closing commits**: none

## Summary

Generation reads and builds the OpenAPI model twice. The output and summary can use different versions.

## Details

The service loads the spec for schema counts but passes a path to the generator, which loads the same file again. If the file changes between reads, the summary can describe a different spec. Pass the loaded model to the private generator.

## Acceptance Criteria

- [ ] One generation builds one model. Verify the summary and generated objects use the same instance even if the source changes.
- [ ] A load failure still produces no files. The public generation API remains usable.

## Out of Scope

- Caching across runs or adding a new dependency.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
