---
type: Report
title: Audit observations for issue 0039
description: Three reproduced findings, other reviewer notes and the missing original list.
tags: [audit, verification, keycloak-cli]
timestamp: 2026-12-20T00:00:00Z
---

# Audit observations for issue 0039

[Issue 0039](../../../issues/0039-reassess-seven-audit-observations.md) remains open. The original audit of `738def5` ended with this statement:

> Seven smaller findings were omitted to keep the report within the requested 20-finding limit.

Commit `ad6bed8` added only [issues 0012–0031](../../../issues/index.md#done) and updated the ledger. The original reports from `audit-commands`, `audit-transport`, `audit-export`, `audit-write` and `audit-model` identify three numbered reviewer findings outside those issues. Neither the reports nor the unranked notes identify the seven omissions. Recover the original list or a contemporaneous mapping before closing the issue.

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

## Other unranked reviewer notes

These are candidates, not the original list. The source references below use `9ba43f9`. The cited test results come from `tmp/follow-proof-race.log` (R) and `tmp/follow-proof-adr.log` (A).

### Transport (`audit-transport`)

- **Final 3xx: fixed in 0024.** `pkg/kcapi/invoke.go:162–165` rejects any final status outside 2xx. `TestAuditInvokeRejectsRedirectedWrite` rejected a redirected PUT and accepted a direct 204 (R:114).
- **First success schema: fixed in 0032.** `pkg/kcapi/invoke.go:174,260–281` selects the exact status, then its range, then the default. `TestADR0001NewOperation/response_schema_follows_status` rejected a 200 integer for a 201 object on both runs (A:23,80791).
- **JSON-shaped text: still reformatted.** `cmd/invoke.go:79–80` and `pkg/mcpserver/server.go:240–241,592–598` encode valid JSON even for `text/plain`. The text examples in `cmd/invoke_test.go:262` and `pkg/mcpserver/server_test.go:272–285` are not JSON. Check whitespace preservation with a JSON-shaped text message.
- **Error size: limits differ.** Raw invocation reads up to 10 MiB plus one byte before checking status (`pkg/kcapi/invoke.go:24,162–170`); `pkg/kcapi/runtime.go:856–859` reads 4 KiB for errors. `pkg/kcapi/transport_paging_test.go:52–64` checks oversized success. Measure bytes read on a large 500 response before changing the limit.
- **Initial spec URL: timeout gap in the library.** With no supplied HTTP client, `New` loads the URL with a background context and the default client before applying `Config.Timeout` (`pkg/kcapi/kcapi.go:76–100,195–203`). The CLI supplies a path (`cmd/root.go:90–95`). Extend `pkg/kcapi/reload_test.go:15–38` with a delayed initial GET.

### Relationship writes (`audit-write`)

- **409: partly addressed by 0012.** Reconciliation checks membership again after a conflict (R:47989–47992). Ordinary additions still report any 409 as unchanged (`pkg/manifest/apply.go:622–625`). `pkg/manifest/admin_test.go:101–124` expects this for a duplicate. Check an unrelated conflict with no membership before changing that behavior.
- **Reconciliation reads: cost unmeasured.** `pkg/manifest/apply.go:208,2040` selects parents after fetching relationships without a parent-type filter (`pkg/manifest/fetch_relationships.go:13–18,47–58`). Count GETs for unrelated parents in `pkg/manifest/apply_reconcile_e2e_test.go:69–112`, which checks writes.

Other notes already covered: `audit-export` duplicate resources and ordered lists (0027, `TestAuditCompareReportsExtraCopy`, `TestAuditCompareUsesRegistryListOrder`); `audit-model` client `access` override (0020, `TestAuditRemoveVolatileOnlyForClient`) and catalog reuse (0031, `TestAuditValidateResourcesBuildsOneCatalog`). All four passed (R:106,108,48117,48121).
