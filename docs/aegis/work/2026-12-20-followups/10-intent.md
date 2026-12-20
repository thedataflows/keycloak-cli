---
type: Task
title: Verification follow-ups
description: Scope and evidence for issues 0037 through 0040.
tags: [verification, audit]
timestamp: 2026-12-20T00:00:00Z
---

# Verification follow-ups

Start: clean `main` at `badcef7`. The [issue ledger](../../../issues/index.md) defines four follow-ups: a second live version, two collection errors, seven audit observations and all mixed triples.

Use the [previous results](../../../adr/conformance-2026-12-20.md) for counts and limits, not as evidence for new cases. Keep [ADRs 0001–0005](../../../adr/index.md) and existing version pairs unchanged. No architecture change is planned. Stop for review if a public contract must change.

The lead runs guarded tests serially with 1,984 MiB and no swap. Require independent review and evidence for each criterion before closure. Do not use host services, weaken error checks or push commits.
