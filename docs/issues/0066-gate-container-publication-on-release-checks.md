---
type: Issue
title: Gate container publication on release checks
description: "The container job can publish a tag even when vet or unit tests fail for the same revision."
tags: [issue, audit, release]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0066: Gate container publication on release checks

- **Type**: bug
- **Status**: in-progress
- **Priority**: high
- **Labels**: [audit, release]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#development)
- **Related code**: [`.github/workflows/release.yml:12–39`](../../.github/workflows/release.yml#L12-L39), [`.github/workflows/release.yml:68–79`](../../.github/workflows/release.yml#L68-L79)
- **Closing commits**: none

## Summary

The container job can publish a tag even when vet or unit tests fail for the same revision.

## Details

The tag workflow tests the binary release job, but the image job has no dependency on it. If the tests fail and the image builds, the registry can still receive the failed revision. Require the existing verification job before allowing publication.

## Acceptance Criteria

- [ ] For a failed check the container push is skipped. Demonstrate the dependency without publishing a real tag.
- [ ] A successful check permits both release outputs for the same commit and retains the existing image tags.

## Out of Scope

- Changing registry credentials, supported platforms or release numbering.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
