---
type: Checkpoint
title: Verification checkpoint
description: Resume issues 0037 through 0040 from the issue commit.
tags: [verification, audit]
timestamp: 2026-12-20T00:00:00Z
---

# Verification checkpoint

Baseline: `main` at `badcef7`. Scope matches the [intent](10-intent.md). Decision: continue with issue registration before implementation. No new test results yet.

- 0037: Add the pinned server and matching spec. Run both live suites.
- 0038: Compare both failed reads with controlled live requests.
- 0039: Recover the original seven observations. If any are missing, keep the assessment open.
- 0040: Add all triples and verify both offline specs.

On resume, compare HEAD and the working tree with this baseline and the [ledger](../../../issues/index.md). Check for changes to scope or evidence before edits. Next: verify the issue commit, then start the tests and audit assessment. Record results and independent review before deleting any completed issues.
