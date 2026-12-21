---
type: Issue
title: Report only generated realm settings
description: "The summary counts several password policies or defense settings even though the generator creates one."
tags: [issue, audit, generate]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0087: Report only generated realm settings

- **Type**: bug
- **Status**: done
- **Priority**: medium
- **Labels**: [audit, generate]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#generate)
- **Related code**: [`cmd/generate.go:34–35`](../../cmd/generate.go#L34-L35), [`pkg/realmgen/internal/generator.go:57–62`](../../pkg/realmgen/internal/generator.go#L57-L62), [`pkg/realmgen/internal/service.go:91–127`](../../pkg/realmgen/internal/service.go#L91-L127)
- **Closing commits**: `6ab20f8`, `6c4947c`

## Summary

The summary counts several password policies or defense settings even though the generator creates one.

## Details

With `--with-password-policies 3 --summary`, the count is three, but any positive count assigns the same single realm setting. The defense option works the same way. Limit singleton settings to zero or one and state the limit in help.

## Acceptance Criteria

- [x] For both options zero omits the setting, one generates it once, and two is rejected before output.
- [x] The summary agrees with the produced manifest. Normal resource counts still allow larger values.

## Out of Scope

- Designing additional password policies or defense profiles.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
