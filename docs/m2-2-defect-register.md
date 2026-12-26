# M2.2 defect register and regression baseline

## M2 maintenance review

On 26 December 2026 the npm registry was unreachable from the verification session. The previous local npm audit report and the installed dependency tree identified two paths to review before distribution.

- `vgpu@0.6.0` pins `@modelcontextprotocol/server@2.0.0`. The app imports browser graphics for the welcome screen. No application use of an MCP HTTP server was identified. The previous report listed [session isolation](https://github.com/advisories/GHSA-jm63-cq47-j5jp), [validation](https://github.com/advisories/GHSA-46jr-4wx8-v453), [authentication](https://github.com/advisories/GHSA-rvq5-wwqv-78pq) and [request limits](https://github.com/advisories/GHSA-f897-62hf-6gxq).
- `vite-plus@1.8.0` brings in `@vitest/browser@5.1.1` and `ws@8.22.2` through development tooling. See the [WebSocket advisory](https://github.com/advisories/GHSA-37g9-w4hg-h9qr).

Run `npm audit` and `npm audit --omit=dev` with registry access before distribution. Evaluate compatible parent package updates against the build and browser tests. The earlier audit count does not establish exposure in a running research workspace.

## Regression history

**M2.4d update.** NS-008 now distinguishes simulation, disabled assistance and a configured model. Unverified status blocks model submission while manual prompt exchange remains available. See the [AI disclosure checks](m2-3-1-browser-checks.md#m24d-ai-disclosure). The earlier findings below are retained for comparison.

**M2.4c update.** NS-004 now blocks a new run with no runnable providers in the browser and server. NS-007 explains when draft evidence is unavailable. Discovery history honors the requested scope, and Recon checks the draft revision before offering a run. See the [discovery verification](m2-3-1-browser-checks.md#m24c-discovery-and-recon).

**M2.4a and M2.4b update.** NS-001, NS-002, NS-003, NS-009 and NS-015 now pass their targeted checks. See the [workspace and screening verification](m2-3-1-browser-checks.md) for scope and reproduction commands. The entries below describe the earlier baseline.

This document preserves the pre-fix results. See the [M2.3 verification and test audit](m2-3-corpus-and-test-audit.md) for current NS-005 and NS-006 results and commands.

26 December 2026 · Application commit `7c289926501c35821734233859ed5b4d786bdac5` · Branch `test/m2-2-regression-baseline`

**Recommendation.** Hold the research pilot until NS-005 and NS-006 are resolved. Both can change which records reach screening without an informed decision. The fixtures demonstrate risk. They establish neither the frequency of these cases nor damage to existing reviews.

## Evidence and status

- **M2.1 browser walkthrough.** Skydive recorded 23 passes and 13 partial results across 36 synthetic checks. The five original defects are D1–D5. Some of the 30 images were retrospective or recreated. Use the walkthrough narrative for chronology. The screenshots alone cannot establish timing or persistence.
- **Earlier HTTP checks.** The separate 24 selected tests passed. They do not establish browser behavior and are excluded from the counts below.
- **M2.2 reproduction.** Ten failing assertions across nine register entries and five passing controls, counting individual cases once. The failures encode proposed acceptance criteria. Some require a product decision, especially NS-009. No production behavior changed.
- **Limits.** The Go feature tests use temporary stores and synthetic input. Frontend tests render React to static markup with supplied data or call a counting helper. They do not exercise browser effects, keyboard interactions, network timing or external services. No live provider, full walkthrough archive restore or export was tested.

| Check | Result on baseline |
| --- | --- |
| Ordinary Go suite | All 20 packages with tests passed, including the new screening recovery control |
| Focused Go cases, twice | Each run had 3 expected failures and 3 passes, including that same recovery control |
| Focused frontend cases | 7 expected failures and 2 passes |
| Go vet including tagged cases and scoped frontend type check | Passed |

## How to reproduce

Use the application root with the pinned dependencies installed. No running application or research workspace is required. Run each command separately in PowerShell.

```powershell
go test -mod=readonly -count=1 ./...
go vet -mod=readonly -tags regression ./...
.\node_modules\.bin\tsc.cmd -p tests/regression/tsconfig.json --pretty false
go test -mod=readonly -tags regression -run '^Test(Regression|ScreeningResume)' -count=2 -v ./internal/corpus ./tests/feature
.\node_modules\.bin\vitest.cmd run --config tests/regression/vitest.config.ts --reporter=verbose
```

The last two commands should exit 1 on this baseline. Verify the specific failures below. A build error, missing fixture or failed control invalidates the run. The Go build tag and explicit Vitest configuration keep open cases separate from ordinary checks. For each approved fix, show its failing case first, add positive and rejection paths, then promote passing coverage into routine CI. Keep unresolved cases visible here. Do not close an item solely because a label disappeared.

## P0 · Protect corpus integrity before a pilot

### NS-005 · Acceptance can freeze unseen records — reproduced over HTTP

In `tests/feature/corpus_stale_preview_test.go`, one actor previews four RIS records. A second action stages another source. The first action posts the current UI payload `{}` to accept. The server returns 201 and a fresh snapshot read confirms **five** records. The test orders requests deterministically. It does not require simultaneous writes. See `CorpusPanel.tsx` and `internal/workspace/corpus.go` (`AcceptCorpus`).

**Close when** acceptance identifies the exact preview and checks it atomically. Reject missing or stale identity with a clear refresh action and no accepted snapshot. Test a genuine stale identity as well as missing identity, a changed source with equal counts, a valid unchanged preview, and safe retry. Preserve previously frozen snapshots.

### NS-006 · Fuzzy matching can join conflicting DOIs — reproduced in the matcher

`internal/corpus/doi_conflict_test.go` exercises `Dedup` in `internal/corpus/corpus.go`. Matching normalized title, surname and year produce one fuzzy cluster for two different DOIs. A second fixture joins a 2023 DOI and a different 2025 DOI through a 2024 record without one. Equal normalized DOIs and matching unkeyed records still merge correctly in the controls.

**Close when** conflicting known DOIs cannot silently become one screening unit, including through intermediate records. Preserve every source record exactly once. Check input permutations and the accepted snapshot. Decide whether an ambiguous middle record stays separate or requires explicit review. Different identifiers can describe related publications. Keep that judgment visible and preserve historical decisions.

## P1 · Prevent misleading actions and protect researcher trust

Frontend cases are in `tests/regression/review.regression.tsx`. Component names below refer to `resources/js/pages` and `resources/js/research`.

| ID and evidence | How to observe it | Acceptance and remaining check |
| --- | --- | --- |
| NS-008 · AI disclosure, render failure | Open `AssistancePanel` on a draft. It promises a simulated provider although `main.go` supports a real gateway. No transmission was observed. | Identify the active mode and explain what may leave the machine before submission. Exercise disabled, simulated and configured modes with a stub. Check the stale discovery availability text in `SettingsPanel` separately. |
| NS-001 · Pending drafts, D1, render failure | Select an existing workspace and hold its drafts request open. `useResearchSession.selectWorkspace` clears drafts. `WorkspacePanel` shows “No drafts yet” and enables creation. | Distinguish loading, error and confirmed empty. Prevent accidental creation while pending. Browser check with slow responses and rapid switching. The cause of an extra draft observed earlier remains uncertain. |
| NS-002 · Returning user, D2/A05, render failure | Reload with a populated catalog and no active selection. `Research` offers first-workspace creation beside saved workspaces. The empty catalog control passes. | Offer a clear reopen path or restore a valid selection. Check deleted selections and genuine first use. Reselecting recovered the work in M2.1. |
| NS-003 · Batch resume, D4/F04, render failure | Reopen Screening. Before lookup, `ScreeningPanel` presents “New batch” and “Create screening batch”. | Indicate lookup or offer a neutral open action until status is known. Reopen the original batch with its vote and seat state after refresh. The recovery control below rules out duplication for its fixture. |
| NS-004 · Empty search plan, D3/D03, render failure | Preview OpenAlex and Crossref with both skipped. `DiscoveryPanel` enables Run search. The offline walkthrough recorded a failed zero-record run. A mixed plan remains runnable in the control. | Explain why nothing can run, prevent submission, and verify no new run is saved. Retain runnable legs in mixed plans. Check the server boundary independently. |
| NS-007 · Recon instructions, render failure plus source inspection | Open `ReconPanel` for a confirmed draft without a successful run. It sends the user to Find for draft search. `Research` and `useDiscovery` use review harvest there. `FreezeReconSession` requires draft scope and `resolveDiscoveryScope` restricts confirmed drafts. | Demonstrate a valid preapproval route with a matching revision or explain when Recon is unavailable. Do not reinterpret a review harvest as draft evidence. A successful live path remains unverified. |
| NS-009 · Screening counts, helper failure and policy question | Give `screening/parts.tsx` an adjudicated disagreement. `batchCounts` reports one disagreement and zero needed. `ScreeningPanel` uses disagreement counts in action guidance. The walkthrough also showed residual seat work after sealing. | Separate historical disagreements, seat progress and actionable work. Confirm the desired meaning before changing the counter. Check one open conflict, one resolved conflict and a sealed batch in the browser. The helper test covers only the resolved case. |

**Passing recovery control.** `tests/feature/screening_resume_test.go` creates one study, votes MAYBE and repeats batch creation with a fresh key. The same batch returns. Backup and confirmed restore to another temporary root preserve the batch, study and vote IDs. Collection retains MAYBE, source `single` and the original parent vote. This covers a single local actor. Two seat labels do not demonstrate independent reviewers.

## Remaining checks and scope decisions

These entries have no failing automated case in this baseline. Reproduce each accepted defect before changing behavior.

| ID and priority | Evidence and next check |
| --- | --- |
| NS-011 · P1 recovery qualification | The walkthrough encountered an existing workspace ID. Collision refusal is expected. In a clean disposable root, restore the full synthetic backup and compare protocol receipt, source provenance, study IDs, votes, adjudication, sealed outcomes and audit history. Verify a second import refuses overwrite. The one-study control covers only part of this. |
| NS-010 · P2 validation and controls, D5/C01 | Trigger invalid protocol input. `useResearchSession.failure` exposes `INVALID_PROTOCOL` and `project_slug`. Check `DraftEditor` add controls by keyboard. Require a field-specific correction, preserved input, visible action labels and accessible names. Retain technical details for diagnostics. |
| NS-014 · P2 protocol history | Compare an approved protocol’s “Planned, not run” text with later discovery activity. Label the approval-time snapshot and display current status separately. Verify the original receipt remains unchanged. |
| NS-013 · Product scope | `Research.createDraft` selects `PRISMA_SLR`. Decide whether the pilot offers Systematic only or exposes Scoping and Rapid. Verify the chosen template survives save and reopen before advertising it. |
| NS-012 · Release scope | Portable export remains unverified. Decide what MAYBE means downstream. If included, round-trip two includes, two excludes and one MAYBE with reasons, original votes and one adjudication. Reconcile counts without silently recoding decisions. |

## Proposed sequence

**M2.3.1 update · NS-015 · P1.** On reopening a partially screened batch, the pending list starts at study 4 but the decision panel displays the already decided study 1. Two isolated Edge runs reproduced the mismatch after voting became available. The batch ID and three votes survived. This is separate from NS-003, which concerns the wording of the reopen action. See the [browser checks](m2-3-1-browser-checks.md) for reproduction and acceptance criteria.

1. Address NS-005 and NS-006 in separate changes, each with its own regression evidence.
2. Verify AI disclosure before enabling external assistance. Stabilize workspace and batch continuity, then search eligibility, Recon guidance and screening counts.
3. Qualify full recovery before using real reviews. Resolve release scope and repeat affected browser checks with contemporaneous evidence in a fresh disposable workspace.
