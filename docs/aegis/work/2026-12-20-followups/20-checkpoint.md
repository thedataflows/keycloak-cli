---
type: Checkpoint
title: Verification checkpoint
description: Final verification of issues 0037, 0038 and 0040 and the evidence missing for 0039.
tags: [verification, audit]
timestamp: 2026-12-20T00:00:00Z
---

# Verification checkpoint

Baseline: `main` at `badcef7`. Commit `01cfe56` recorded issues 0037–0040 and the [intent](10-intent.md) before implementation. The [ledger](../../../issues/index.md) lists the current owners.

The [final evidence](90-evidence.md) covers the source and tests in `6b503de`, including the correction that preserves client IDs in role maps. The five guarded suites ran separately. Each exited 0. Independent checks of the live, offline, unit and race results found no remaining blocker for 0037, 0038 or 0040.

- 0037: The metadata regression first reproduced unwanted user updates. Review also exposed lost role-map keys. After both fixes, all 12 live tests passed on each server. The three canonical replays sent no writes.
- 0038: Direct GETs matched the collection errors. The `delete_account` configuration returned 400 on both servers. The `master-realm` node check returned 200 on 26.6.2 and 403 on 26.7.1. The positive controls returned 200 on both.
- 0040: Each spec passed 231 populated selections and 237 fresh cases, including 185 distinct sets after prerequisites and fixed cases.
- 0039 remains open. The [reassessment](audit-observations.md) reproduced three reviewer findings. The original audit did not name the seven omissions. Other candidate notes cannot establish that list.

Next for 0039: recover the original list or an equivalent record. Match each observation to a source and verify it independently. Do not substitute the seven diagnostic functions for the missing list.
