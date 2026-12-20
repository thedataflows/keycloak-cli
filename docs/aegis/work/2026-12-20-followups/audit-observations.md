---
type: Report
title: Audit observations for issue 0039
description: Three reproduced findings, other reviewer notes and the missing original list.
tags: [audit, verification, keycloak-cli]
timestamp: 2026-12-20T00:00:00Z
---

# Audit observations for issue 0039

[Issue 0039](../../../issues/0039-reassess-seven-audit-observations.md) remains open. The audit of `738def5` reported seven smaller observations outside the 20 published findings but did not name them. The [checkpoint](20-checkpoint.md) records the omission. The five original reviewer contexts were `audit-commands`, `audit-transport`, `audit-export`, `audit-write` and `audit-model`. Three numbered reviewer findings were outside [issues 0012–0031](../../../issues/index.md#done). No source maps all seven omissions to findings. Recover the original list or a contemporaneous mapping before closing the issue.

## Diagnostic evidence

`check-output` and `check-compare` supplied temporary tests. `prove-diag` independently reviewed the patches and results. `check-notes` checked the additional source observations. These reviews do not establish the missing identities. The cited Go files match `badcef7`. The logs and patches are local files, not committed tests.

- `tmp/follow-diagnostic.log` (D): **exit 1** at line 80621. Seven top-level `TestADRFollowup` tests failed (lines 72, 87, 95, 102, 121, 131 and 80535). The number of test functions does not identify seven original observations.
- `tmp/follow-matrix.log` (M): **exit 1** at line 161712. The relationship-only comparison failed with both offline specifications (lines 3, 80785, 80792, 161646). This run did not test the CLI cases on both versions.
- To repeat the experiments, restore the temporary tests from `tmp/follow-output.patch` and `tmp/follow-compare-timeout.patch` in an isolated copy of the follow-up source. Run the guarded `unit` and `adr` suites separately. The tests use local HTTP servers, a recording transport and temporary directories, not a live realm. These failures show current behavior, not fixes.

## Three findings from the original reviewer reports

- **`audit-commands` #2: upload can write before the report fails.** A missing report parent or a directory with `--force` allowed two GETs and a user POST before file creation failed (D:72–86). In a separate test the POST returned 500 and another writer created the report. The file stayed intact, but the command returned only “already exists” (D:87–93). `pkg/output/output.go:24–52` checks existence, not whether creation will work. `cmd/upload.go:40–60` reports output errors before apply errors. A retry can repeat a write. Reject invalid destinations before applying and return both errors if both operations fail.
- **`audit-transport` #3: automatic token requests lack the CLI deadline.** Set a 400 ms timeout, supply no valid access token and reject refresh in a recording transport. Neither refresh nor password fallback had a request deadline (D:131–139). `pkg/kcapi/runtime.go:67–84` sets the API client timeout but forwards the caller context to `pkg/auth/internal/service.go:168–178`. The explicit command sets a deadline (`cmd/admin_token.go:27`). Apply the same limit to automatic token requests to prevent a stalled login. This test did not time a stalled server.
- **`audit-export` #4: relationship-only comparison reports a false difference.** Apply group `devs` and its default-group membership. Comparing both matched. Comparing only the membership reported an unexpected group with zero missing or extra relationships (D:80535–80541; M:80779, 161640). `pkg/manifest/compare.go:47–67,81–88` fetches parameter types but excludes only absent owner types and unrequested children. Exclude lookup-only resources while retaining checks for explicitly declared types.

## Other notes from the original command inspection

These four `audit-commands` notes are candidates, not a reconstruction of the other four omissions.

- **Empty input.** Upload an empty directory: no requests, no error (D:95–101). `cmd/upload.go:25–40` checks the argument count; `pkg/manifest/manifest.go:124–154` can return an empty result. A job can appear successful without applying anything. Reject empty input or explicitly report a no-op.
- **File creation and close errors (source only).** A competing file created between the final check and `os.Create` can be truncated without `--force` (`pkg/output/output.go:43–48`). A failed close can go unreported (`cmd/upload.go:83`, `cmd/fetch.go:110`, `cmd/compare.go:68`, `pkg/output/output.go:384`). Test exclusive creation and injected close failures. D:87–93 exercised an earlier collision, not this race.
- **Partial or stale export.** Export Bob, then Alice and Bob without force: the collision left Alice on disk. Force an Alice-only export over both users: reload still returned both (D:102–118). `pkg/output/output.go:343–376` writes one file at a time. Reuse can reintroduce unwanted resources. Use a fresh directory or reject an ambiguous destination; do not delete unrelated files.
- **Canonical JSON example.** At `badcef7`, the example at `README.md:75` omitted `-f json`. Parsing those arguments and rendering a user produced table output in the `.json` file. The `-f json` control ran with no reported failure (D:119–128; `tmp/follow-output.patch:130–147`). `cmd/fetch.go:19,114–121` selects format independently of the filename. The corrected example specifies `-f json`.

## Additional source risks

The first three notes came from `audit-write`, the last two from `audit-export`. These are source risks, not observed runtime failures or proof of the original list. The scenarios below are proposed checks.

- **Relationship read** (`pkg/manifest/apply.go:540–555,600–609`): return 500 on the existence check. A discarded error can look like absence. Check that no redundant write follows.
- **Delete lookup** (`pkg/manifest/apply.go:141–154,257–267`): fail the initial parent lookup during a child-first delete. Check that a missing ID mapping cannot cause a wrong request and that the lookup error reaches the caller.
- **Realm finalization** (`pkg/manifest/apply.go:185–195,302–311`): fail the first of two deferred realm updates with continue-on-error disabled. Both updates run before error handling. Check that processing stops at the first failure.
- **Parent filter** (`pkg/manifest/fetch.go:634–655`): return 403 for the parent list with and without `--parent`. A supplied name becomes a raw path value and can hide the lookup error. Distinguish an unavailable listing operation from a failed read.
- **Reference cost** (`pkg/manifest/fetch.go:1070`, `pkg/manifest/references.go:38–40,67–79,106–135`): export UUID-rich data from multiple realms. Count collection reads and scans per candidate type and realm before changing lookup scope. No performance regression was measured here.
