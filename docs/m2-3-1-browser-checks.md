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

## Observations on 26 December 2026

Two consecutive builds and runs in headless Edge produced the same results. Both exited 1 on NS-015. A different failure warrants investigation.

| Journey | Observable result |
| --- | --- |
| Draft continuity | Created a workspace and draft, saved a title, waited for revision 2 in the draft list, reloaded, reselected the workspace and verified the persisted editor value. |
| Two-tab corpus acceptance | A displayed four studies. B staged a fifth. A saw a warning and refreshed preview. An independent snapshot request confirmed that nothing was accepted. A second explicit click froze five studies. |
| Screening persistence | Recorded INCLUDE, MAYBE and INCLUDE on consecutive studies. Reloaded, reopened through the current Create screening batch action and confirmed the original batch ID, three vote outcomes and two pending studies. |
| NS-015 · Selection on resume | The pending queue started at study 4. The selected record was study 1. Voting was enabled. |

## NS-015 acceptance criteria

In `resources/js/research/screening/ScreeningPanel.tsx`, the creation path selects the first entry of the complete batch after reloading. The selected record can therefore fall outside the current queue. On resume, select the first eligible study in the active queue, or show the empty state when none remain. Keep the existing batch, seat and decisions. Confirm that opening an already decided record from the Decided view still works.

The regression waits for the Include action to become enabled. A navigation button can be enabled while the collection request is pending. Sampling at that moment can hide the defect. Preserve the final selection assertion when changing the resume control.

## Scope and maintenance

The separate `npm.cmd run test:regression` command runs the M2.2 static React checks. Those nine cases had seven known failures and two passes. The browser journeys cover persistence and exact acceptance. They do not replace checks for pending loads, misleading labels or provider eligibility.

Playwright replaces the original custom WebSocket runner. Keep the pending-study assertion active until the selection defect is resolved.
