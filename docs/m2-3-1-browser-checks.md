# M2.3.1 browser regression checks

Run from the application root with Go, Node 24, the locked npm dependencies and an installed Chromium browser. On Windows the runner tries Edge first, then Chrome. Set `CHROME_BIN` to override the executable path.

```powershell
npm.cmd run test:browser
```

The runner builds the current Go application and frontend in a new temporary directory, starts a loopback server on an assigned port and creates a fresh browser profile. Discovery stays offline. Each run uses synthetic inputs and its own database. The runner closes its child processes and removes the temporary directory on normal completion or test failure. It never attaches to an existing browser session.

The browser executes DOM actions against the built React application. File input uses synthetic RIS data. A separate approved review is prepared through the application's authenticated HTTP API. The fixture setup does not exercise approval through the UI. The suite does not measure pointer hit targets, keyboard navigation or visual layout.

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

The current runner uses Node's built-in WebSocket support and the Chromium DevTools protocol. No new dependency was installed. Evaluate migration to Playwright when the registry is available before expanding the browser harness.
