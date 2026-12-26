# M2.3 corpus integrity and test quality review

26 December 2026 · Based on application commit `7c28992`. Local changes under review.

## What changed

**NS-005.** The corpus preview now returns `preview_digest`. The client posts this value with the acceptance request. The store uses the existing write transaction to compare the approved protocol, review ID, deduplication version, ordered source IDs and hashes, and the exact study data. A missing digest receives 422. A stale one receives 409 with `CORPUS_PREVIEW_STALE`. The client reloads the preview and requires a new click. Identical requests can reuse the same key. Reusing a successful key for a different digest returns a conflict.

Clients sending the previous empty payload need to refresh or update. Reads of frozen snapshots use the stored records. This change introduces no database migration.

**NS-006.** New snapshots use `corpus-dedup-v2`. If a connected group of possible matches contains more than one normalized DOI, only exact DOI matches merge within that group. This conservative policy can leave additional duplicates for human review. It avoids assigning an ambiguous unkeyed record to whichever DOI appears first. Existing frozen snapshots retain their stored version and membership. No historical archive was converted or independently qualified.

## Regression evidence

| Risk | Before | Evidence after the change |
| --- | --- | --- |
| Unseen source | A preview of four records could freeze five | HTTP tests reject missing, foreign and outdated digests. A new source with diagnostics and zero records also invalidates the preview. Each refusal leaves no snapshot. Refreshing allows the five-record snapshot. |
| Conflicting identifiers | Two distinct DOIs merged directly and through a third record | Matcher tests exercise both cases and all six input orders for the bridge. An HTTP snapshot read returns four studies with the same bibliographic fields and four distinct DOIs. |
| Overly conservative matching | Risk of suppressing legitimate matches | A mixed fixture retains exact DOI matches inside a conflict and unrelated fuzzy matches outside it. Existing representative, abstract and provenance tests remain in place. |
| A test passing for the wrong reason | The protocol tamper check accepted any status of 300 or greater | The test obtains a valid preview before tampering, then requires 409 and `INTEGRITY_FAILURE`. |
| Go and frontend disagree on the new field | Corpus preview was absent from the shared fixture | `TestJSContractsMatchGoWireTypes` checks the serialized Go fixture. `resources/js/research/contracts.ts` separately assigns it to `CorpusPreview` during TypeScript checking. Both checks are needed. |

The M2.2 defect register records the original failing baseline. NS-005 and NS-006 now run in the ordinary Go suite. Recheck them from the application root with installed dependencies.

```powershell
go test -mod=readonly -count=2 -run 'TestRegression|TestResearchCorpusHTTPJourney|TestScreeningResume|TestJSContracts' ./internal/corpus ./tests/feature
go test -mod=readonly ./...
go vet -mod=readonly ./...
npm.cmd run types:check
```

## Test audit

Inventory found 468 top-level Go test functions in 96 files and nine cases in the dedicated React regression file. The review sampled representative tests and their production paths. It did not inspect each assertion or measure coverage by mutation testing.

| Recommendation | Evidence and reason |
| --- | --- |
| Keep the draft and provider tests | `TestResearchDraftJourney` covers rejected writes, persistence and audit links across HTTP and SQLite. `TestFetchStopsAtReportedTotal` checks a concrete arXiv paging boundary. Removing these would lose evidence at different system boundaries. |
| Keep the contract checks together | Go verifies the JSON fixture and TypeScript checks assignability. Running only one can miss incompatibilities. A fixture cannot guarantee that the UI actually uses a field. |
| Consolidate repeated scenarios | The DOI bridge and input permutation tests used the same records. They now share one case asserting exact membership in every ordering. A separate mixed case guards against a blanket ban on fuzzy matches. |
| Replace fragile UI assertions | In `tests/regression/review.regression.tsx`, NS-003 could pass after removing both labels while still offering no resume path. Require a researcher to reopen a batch and see the same vote. NS-001 should delay drafts, switch workspaces and resolve requests out of order. NS-004 should verify no request for an unavailable plan and one request for a mixed plan. |
| Clarify the screening policy | NS-009 assumes the disagreement count means work remaining. A historical count can be legitimate. Assert the pending action separately from the historical total before making this a release gate. |
| Improve routine verification | `verify-local.ps1` runs Go and server checks. The frontend regression command is separate. No tracked GitHub Actions workflow was found. Add type checking and build verification to the routine gate, then promote each corrected browser scenario as it becomes reliable. |

The opt-in React suite still has seven failures and two passes. It uses static rendering and controlled inputs. Do not interpret a text match as proof that a user completed a task. No existing suite was deleted.

## Remaining verification

1. In a fresh disposable workspace, open the same four-record corpus in two tabs. Stage a fifth record in B. Accept in A. Verify the warning, updated count, no automatic acceptance and a successful second explicit click. Refresh and inspect the frozen studies.
2. Restore a genuine v1 archive into another disposable root. Compare stored fingerprint, membership, protocol binding and screening decisions before and after opening it. Never regenerate an accepted corpus to make this check pass.
3. For future test removal, identify a realistic defect, show which retained check detects it and confirm the removed case covers no independent boundary.
