# Nexus Scholar

**A local-first workspace for planning a literature review, collecting studies and screening records.**

A review team needs to know exactly what it approved before searching for studies. Nexus Scholar turns a structured draft into a versioned protocol with a fingerprint and an approval receipt. The workspace keeps the draft history, approved protocol, and audit events together so the team can inspect its decisions and recover the same record from a backup.

## Read a PDF without a review

On Windows, choose **Open PDF** from the research screen and paste the absolute path of a local PDF. Reading is temporary: opening or closing the file does not add it to your library. Navigate pages and use **Mark area** to select a table, figure or passage. The selection offers **Note** and **Save evidence** actions. Add a note in the optional private panel, then choose **Save evidence and private note**. The toolbar hides as you scroll down and reappears when you scroll up. To mark with a keyboard, focus the page, use the arrow keys and press Enter at each corner; hold Shift for larger steps. The original PDF is not modified.

Reopen a saved region from **My library** after restarting. If the file moved, choose **Locate original** and supply the same bytes at their new path. A changed file cannot silently replace the saved source; select new evidence from it instead. Notes are personal and are not published to a review. Personal evidence is stored in the local catalog; workspace backups do not include it or the original PDFs. Preserve both separately.

The Windows reader requires a compatible PDFium library supplied separately. Set the absolute path in `SCHOLAR_PDFIUM_DLL` before starting the app, or place `pdfium.dll` beside the executable. If unavailable, reading is unavailable while the rest of the application remains usable. The reader accepts local fixed or removable drive paths and does not perform OCR. Temporary sessions expire after 30 minutes.

## From research question to screening

1. **Define the review.** Create a workspace and record the research questions, eligibility criteria, and search intent in a structured draft.
2. **Review the protocol.** Generate a preview from a saved revision. Inspect its content and required acknowledgments before approving it.
3. **Approve a specific revision.** Approval records the exact previewed content as immutable protocol version 1, along with its fingerprint and receipt.
4. **Collect references.** Import RIS or NBIB files in Corpus. With live discovery enabled, use Find to preview a search and stage results. Inspect the corpus preview before accepting it.
5. **Screen studies.** Record decisions, resume at a pending study, resolve disagreements and seal the batch. Reviewer seats are local labels within one installation.

You can inspect the audit history, back up the workspace and verify a package during staged restore.

## Current scope

The formal review workflow ends at screening. Project-linked extraction and synthesis are outside this scope. For an offline trial, import a synthetic reference file. Live searches require `NEXUS_DISCOVERY=live` when starting the app and may send queries and contact details to providers.

AI assistance is optional. Draft with AI sends the brief and saved draft details to the active model. Review its destination before sharing sensitive material. You can also copy a prompt and import suggestions manually. Proposed edits require researcher approval.

## Run locally

Requires Go 1.27.5+ and Node.js 22.18+ on the 22.x line or 24.11+. Windows is the tested platform.

Use a fresh data root for this development version. The application uses Scholar Discovery v0.1.1. Older search history uses different fingerprints and has no migration path in this branch.

~~~powershell
npm.cmd ci
npm.cmd run build
go run .
~~~

The launcher opens a browser session on a loopback address. Workspace data is stored in the local NexusScholar user configuration directory by default. For an isolated trial, set `$env:NEXUS_DATA_ROOT = Join-Path $env:TEMP ([guid]::NewGuid().ToString())` before running `go run .` in a new PowerShell session.

## Architecture and verification

Go compiles and validates protocols. [Scholar Discovery](https://github.com/nexus-scholar/scholar-discovery) provides search planning, execution, provider adapters and identifier lookup as a pinned Go dependency. [Scholar Corpus v0.2.0](https://github.com/nexus-scholar/scholar-corpus/releases/tag/v0.2.0) parses RIS and NBIB, proposes DOI groups and supplies advisory evidence for different titles within those groups. Nexus Scholar controls protocol authorization, citation chasing, persistence, audit history and corpus acceptance. Laravel for Go serves the application, and React renders the Review Desk.

Discovery staging freezes the ordered normalized records as JSON. Each occurrence carries its run ID, zero-based ordinal and complete Discovery record, including provider metadata and open-access status. Synthetic provider IDs identify content only. Discovery duplicate hints do not determine study membership. Uploaded RIS and NBIB exports retain their original bytes.

The preview and snapshot APIs return candidate pairs, evidence, conflicts and a truncation flag. Candidates remain separate unless a researcher explicitly groups them. The limit of 10,000 applies only to suggestions. Before acceptance, inspect possible duplicates, source records and identifier conflicts. Individual decisions change the proposed grouping; unresolved overlaps, changed evidence and unsafe proposed groups block acceptance until reviewed. For unselected fields, the preferred record is the fallback, shown with its source in the preview. Acceptance freezes the grouping and field provenance; existing snapshots and screening votes are unchanged.

Title comparisons are advisory and do not determine whether records describe the same work. Connected candidate sets show each constituent DOI title advisory. This version does not reinterpret unaccepted sources staged with an earlier Corpus version; use a fresh review and reimport them. Accepted snapshots remain available with their recorded provenance.

Batch review offers only complete, non-overlapping groups with consistent evidence. Inspect the records, select groups, choose a preferred record for each and give a rationale before approving; approval is explicit and limited to 50 groups at a time. Excluded groups remain available for individual review. Before acceptance, an unchanged batch can be undone as a whole; if any of its decisions has changed, review and undo those decisions individually. Batch actions and reversals are recorded in the decision history.

Undo restores the underlying matching proposals, which can still contain automatically grouped records. A temporary submission error leaves the batch draft available for retry; a stale preview requires a fresh review.

Use a fresh workspace for this version. Workspace schema 13 adds a distinct Discovery source format. Older staged sources without a parser marker cannot be mixed with new imports or rematched. Opening an older workspace can advance its schema, so preserve a backup before upgrading.

~~~powershell
go test ./...
go vet ./...
npm.cmd run types:check
npm.cmd exec -- tsc --noEmit -p tests/regression
~~~

The Go suite checks canonical protocol bytes against reference fixtures and covers concurrent approvals, retry behavior, audit corruption, and backup and restore.

### Browser and component tests

Use the project-local tools from the application root. After `npm.cmd ci`, install the matching Chromium headless shell once and repeat after upgrading Playwright.

~~~powershell
npm.cmd run setup:browser
npm.cmd run test:browser -- --list
npm.cmd run test:browser
npm.cmd run test:regression
~~~

Playwright Test builds the app, starts its own loopback server and uses a fresh database and browser context for each journey. Vitest runs the separate React regression checks. Run `npm.cmd run check` separately to inspect formatting and lint findings. Existing formatting differences remain outside CI.

## License

See [LICENSE.md](LICENSE.md) and [third-party notices](THIRD-PARTY-LICENSE.md). Bundled font licenses are in `resources/fonts/`.
