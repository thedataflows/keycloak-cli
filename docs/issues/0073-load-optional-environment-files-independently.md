---
type: Issue
title: Load optional environment files independently
description: "Honor a local or development environment file when an earlier optional file is absent."
tags: [issue, audit, cli]
timestamp: 2026-12-21T00:00:00Z
---

# ISSUE 0073: Load optional environment files independently

- **Type**: bug
- **Status**: in-progress
- **Priority**: medium
- **Labels**: [audit, cli]
- **Assignee**: lead
- **Related**: [Command reference](../../README.md#environment-setup)
- **Related code**: [`cmd/root.go:99–107`](../../cmd/root.go#L99-L107), [`vendor/github.com/joho/godotenv/godotenv.go:51–60`](../../vendor/github.com/joho/godotenv/godotenv.go#L51-L60)
- **Closing commits**: none

## Summary

Honor a local or development environment file when an earlier optional file is absent.

## Details

Set the base URL only in `.local.env` and omit `.env`. The loader returns on the first missing file, and the CLI ignores the error. It can use the default server instead of the configured server. Load each file in order, ignore only missing files and report invalid input without printing values.

## Acceptance Criteria

- [ ] With no process override, each supported file works alone, including a development file with no local file.
- [ ] Process variables retain precedence and earlier files win for duplicate keys.
- [ ] An invalid existing file produces a clear error without revealing its contents.

## Out of Scope

- Changing flag names, environment names or token persistence.

## Notes

Repository audit at `1687f8f`. Source review only. The checks above are proposed regression tests.
