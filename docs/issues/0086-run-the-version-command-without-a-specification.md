---
type: Issue
title: Run the version command without a specification
description: "The documented standalone version command encounters the global required spec flag before its special handling runs."
tags: [issue, audit, cli]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0086: Run the version command without a specification

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, cli]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#version)
- **Related code**: [`cmd/root.go:24–29`](../../cmd/root.go#L24-L29), [`cmd/root.go:113–132`](../../cmd/root.go#L113-L132), [`vendor/github.com/alecthomas/kong/kong.go:346–353`](../../vendor/github.com/alecthomas/kong/kong.go#L346-L353), [`vendor/github.com/alecthomas/kong/context.go:250–259`](../../vendor/github.com/alecthomas/kong/context.go#L250-L259), [`cmd/version.go:7–13`](../../cmd/version.go#L7-L13)
- **Closing commits**: none

## Summary

The documented standalone version command encounters the global required spec flag before its special handling runs.

## Details

Run `keycloak-cli version` in a clean directory without a specification environment setting. Kong checks required flags before the after-apply hook and version dispatch. Require a spec only for commands that consume one.

## Acceptance Criteria

- [ ] The standalone command prints the application name and version and exits zero without network access.
- [ ] A command that needs the specification still reports a missing path before it sends requests. Help remains available.

## Out of Scope

- Changing release version formatting.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
