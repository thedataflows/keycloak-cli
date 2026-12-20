---
type: Issue
title: "ISSUE 0025: Generate complete manifests without damaging existing files"
description: "Preserve existing files on encoding failure and produce one complete set of generated data."
tags: [issue, generate, output]
timestamp: 2026-12-20T00:00:00Z
---

# ISSUE 0025: Generate complete manifests without damaging existing files

- **Type**: bug
- **Status**: done
- **Priority**: high
- **Labels**: [generate, output]
- **Assignee**: red-io
- **Related**: none
- **Related code**: [`cmd/generate.go`](../../cmd/generate.go), [`cmd/generate_test.go`](../../cmd/generate_test.go), [`pkg/output/output.go`](../../pkg/output/output.go), [`pkg/manifest/manifest.go`](../../pkg/manifest/manifest.go)
- **Closing commits**: `04414f6`

## Summary

Preserve existing files on encoding failure and produce one complete set of generated data.

## Details

Audit finding 14 at `738def5`.

The TOML encoder rejects a top-level resource array after the old output has been truncated. A second generation can leave an obsolete relationship file in the directory. JSON stdout can contain two documents.

## Acceptance Criteria

- [x] TOML generation encodes the resources under a document key. A failed overwrite leaves the original bytes intact.
- [x] Generate realm A with relationships, then realm B without them in the same directory. An accepted overwrite loads only B and no old relationships; a rejected overwrite leaves the original set intact.
- [x] With relationships, JSON stdout is one valid document. The loader reads both resources and relationships from it.

## Out of Scope

- Adding other output formats or changing the Keycloak API.

## Notes

Verified by `TestAuditGenerate`.
