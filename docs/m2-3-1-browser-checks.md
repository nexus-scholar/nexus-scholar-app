# M2.3.1 browser regression checks

Run from the application root with Go and Node 24. The lockfile pins Playwright and Vitest as direct development dependencies. The test runner comes from `playwright/test`. No global CLI is required.

```powershell
npm.cmd ci
npm.cmd run setup:browser
npm.cmd run test:browser -- --list
npm.cmd run test:browser
```

The setup command downloads the matching Chromium headless shell. Rerun it after a Playwright upgrade. For an offline Windows development session with a redirected local application directory, the configuration can reuse a cached Playwright headless shell from the user's profile. The runner prints the fallback revision. Set `CHROME_BIN` to choose an executable explicitly. CI should install the matching browser. Browser binaries and screenshots stay outside version control.

Playwright builds the current Go application and frontend in a temporary directory per worker. Every test uses a fresh browser context, loopback server and temporary database. Discovery stays offline. The fixture cleans up after normal completion or failure. Tests upload synthetic RIS files and prepare approved reviews through the authenticated HTTP API. Approval through the UI, keyboard navigation and visual layout are separate checks.

Use `npm.cmd run test:browser -- --grep "stale preview"` to isolate the two-tab journey. Failure screenshots are written under the ignored `.test-runs/playwright/` directory. Keep these local and review them before sharing.

## M2.4d AI disclosure

Run `npm.cmd run test:browser -- --grep NS-008` for the four disclosure journeys. The full suite includes fourteen journeys.

- A fresh installation has no configured model. Check that automatic submission is disabled and Copy prompt is available.
- Substitute an unknown mode, a simulation and a changed connection. Verify that the researcher sees the new destination before a second click can submit.
- Simulate an unavailable settings service and a lost response. Verify that a changed brief cannot silently resend the earlier text.
- Configure an OpenAI-compatible stub on the loopback interface in a disposable installation. Count requests and inspect the synthetic brief and saved revision sent after the explicit action. No external AI service is needed.

The settings API reports the effective assistance mode separately from gateway availability. The drawer checks settings again before submitting. This check does not lock the gateway configuration during asynchronous execution. These tests do not evaluate the accuracy of model suggestions.

## M2.4c discovery and Recon

Run the three discovery checks with `npm.cmd run test:browser -- --grep NS-00[47]`.

- NS-004 uses the offline server's own plan. The UI explains why search is disabled. An authenticated direct submission of the same options must return HTTP 422 on the providers field and leave history empty.
- NS-007 opens Recon for an approved review with no eligible run. Find searches the approved review and cannot create draft evidence.
- A separate NS-007 check substitutes synthetic history only for the draft request. It offers the matching revision and excludes an earlier revision and review harvest. It stops before freezing evidence.

Go tests cover mixed plans with fake providers, replay during a provider outage and scope filtering across two drafts. These checks do not execute a live provider search or add a draft search workflow to Find.

## M2.4a and M2.4b verification

The M2.4a and M2.4b suite ran seven journeys. To repeat the current suite with separate databases, use `npm.cmd run test:browser -- --repeat-each=2`.

| Area | What the browser checks |
| --- | --- |
| NS-001 | Hold a draft request open, refuse it, then retry successfully. Creation remains disabled during the request and after failure. Deliver an older response after switching to an empty workspace and verify the correct list remains visible. |
| NS-002 | Reload and reopen a saved title. Simulate a catalog outage, retry and verify the saved review is available without first-use instructions. |
| NS-005 | Verify that accepting a stale preview across two tabs requires a fresh decision. |
| NS-003 and NS-015 | Reopen through the neutral batch action. Check the same batch, three original votes, two pending records and study 4 selected. Verify that the Decided view still shows the recorded outcomes. |
| NS-009 | Use two local seat labels. Resolve an open disagreement, verify its removal from pending work, seal the batch and reopen it read-only. The historical disagreement remains distinct from pending adjudication. |

The setup button uses the existing idempotent batch operation. Switching workspaces remains an explicit researcher action after reload. The screening checks cover two seats under one local actor. They do not establish independent reviewer identity.

## M2.3.1 baseline on 26 December 2026

Two consecutive builds and runs in headless Edge produced the same results. Both exited 1 on NS-015. A different failure warrants investigation.

| Journey | Observable result |
| --- | --- |
| Draft continuity | Created a workspace and draft, saved a title, waited for revision 2 in the draft list, reloaded, reselected the workspace and verified the persisted editor value. |
| Two-tab corpus acceptance | A displayed four studies. B staged a fifth. A saw a warning and refreshed preview. An independent snapshot request confirmed that nothing was accepted. A second explicit click froze five studies. |
| Screening persistence | Recorded INCLUDE, MAYBE and INCLUDE on consecutive studies. Reloaded, reopened through the current Create screening batch action and confirmed the original batch ID, three vote outcomes and two pending studies. |
| NS-015 · Selection on resume | The pending queue started at study 4. The selected record was study 1. Voting was enabled. |

## NS-015 original behavior and acceptance criteria

In `resources/js/research/screening/ScreeningPanel.tsx`, the creation path selects the first entry of the complete batch after reloading. The selected record can therefore fall outside the current queue. On resume, select the first eligible study in the active queue, or show the empty state when none remain. Keep the existing batch, seat and decisions. Confirm that opening an already decided record from the Decided view still works.

The regression waits for the Include action to become enabled. A navigation button can be enabled while the collection request is pending. Sampling at that moment can hide the defect. Preserve the final selection assertion when changing the resume control.

## Scope and maintenance

The separate `npm.cmd run test:regression` command runs nine React and helper checks. After M2.4a and M2.4b, six pass. NS-004 (search eligibility), NS-007 (Recon instructions) and NS-008 (AI disclosure) remain open.

Playwright replaces the original custom WebSocket runner. Keep the pending-study assertion active to prevent a recurrence.
