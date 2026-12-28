# Nexus Scholar

Nexus Scholar is a local research workspace for reading scientific papers and screening studies for a literature review. You can start with a single PDF, save a figure or table with a private note, and return to the exact region on the original page without creating a project.

[Read a PDF](guide/README.md#read-a-pdf-without-a-review) · [Run a review](guide/README.md#from-research-question-to-screening) · [Set up the app](guide/README.md#run-locally) · [Run the tests](guide/README.md#architecture-and-verification)

## Start with a paper

Choose **Open PDF**, then **Mark area** around a result you want to revisit. Choose **Save evidence** to keep the selection in **My library**. Opening a file alone leaves it out of your library.

For example, mark a row in a results table and note which treatment and units it uses. When you reopen the evidence, Nexus Scholar checks the source file before showing the saved region. If the paper moved, use **Locate original** to select an identical copy.

Keep the original PDFs and personal catalog backed up separately. Review workspace backups exclude both.

## Start with a research question

1. Draft your question and eligibility criteria, then approve a specific version of the review protocol.
2. Import RIS or NBIB files, or enable live search to find studies.
3. Compare possible duplicates, inspect where each field came from, and choose which records to group.
4. Screen titles and abstracts, resolve disagreements, and inspect the decision history.

The formal review workflow currently ends at screening. AI drafting is optional, and you decide which suggestions to accept. Live search and AI requests can send information to external providers.

## Run locally

This development version is tested on Windows. Use Go 1.27.5 and Node.js 24.x (24.11 or later). If you already have research data on this computer, [choose a fresh data directory](guide/README.md#run-locally) before your first trial.

From the repository root, run the following in PowerShell.

```powershell
npm.cmd ci
npm.cmd run build
go run .
```

The app opens in your browser and stores data locally. The PDF reader requires a separately supplied PDFium library. Follow the [Windows reader setup](guide/README.md#read-a-pdf-without-a-review) to configure it. You can use the review workflow without PDFium.

## Related Go libraries

- [Scholar Documents](https://github.com/nexus-scholar/scholar-documents) renders PDF pages and locates saved evidence.
- [Scholar Discovery](https://github.com/nexus-scholar/scholar-discovery) searches scholarly sources and looks up identifiers.
- [Scholar Corpus](https://github.com/nexus-scholar/scholar-corpus) parses reference exports and identifies possible duplicates.

[License](LICENSE.md) · [Third-party notices](THIRD-PARTY-LICENSE.md)
