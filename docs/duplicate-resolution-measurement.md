# Advisory duplicate assessment on three public exports

This measurement uses exact public files and the staged application preview. It does not evaluate correctness against adjudicated duplicates or measure researcher effort.

| Source | Pinned GitHub path | Git blob SHA | Records | Parser diagnostics |
|---|---|---|---:|---:|
| PubMed NBIB | [revtools restoration_pubmed.nbib](https://github.com/mjwestgate/revtools/blob/d9bf7fecd4f210d11eb54e97f42c2bce545fd2da/examples/restoration_pubmed.nbib) | `68f201f5624c2ac7100e2b2c62aacb6dd7d0276c` | 104 | 0 |
| Scopus RIS | [revtools restoration_scopus.ris](https://github.com/mjwestgate/revtools/blob/d9bf7fecd4f210d11eb54e97f42c2bce545fd2da/examples/restoration_scopus.ris) | `5db51ed80fa26656d0956d99bee0fc77314e613a` | 286 | 1 |
| Web of Science RIS | [ASySD wos_test.ris](https://github.com/camaradesuk/ASySD/blob/7b240f14284e74d4d726e3a9a7e3c4e2bfd8a7f3/tests/testthat/wos_test.ris) | `20c6e386b6382209a2d2a7b87a63d69bcc3eef00` | 50 | 100 |

The local Git blob hashes matched the source blobs at the pinned commits. The test also verifies each input SHA-256. A fourth local Zotero export did not match the pinned source blob and was excluded.

The three inputs were staged into one synthetic review. Corpus produced 440 records, 359 proposed studies, 81 non-singleton proposed groups, no candidate pairs and no truncation. All 81 groups received `individual_review`. Eighty reported differing source author lists. One reported `IMPORT_RIS_ABSTRACT_CONTINUATION`. All 81 groups contained at least one NBIB record.

All 104 PubMed records contained both AU and FAU author lists, and all 104 differed under the current literal case-folded comparison. This demonstrates a substantial conservative fallback on this sample. It does not establish that the records differ in authorship, nor does it prove all individual-review outcomes arose solely from AU/FAU formatting. The source warning rule likewise treats any record-level or source-level parser diagnostic conservatively.

To reproduce, place the exact three files under a local directory, set `NEXUS_PUBLIC_CORPUS_SAMPLES` to that directory for the test process, and run:

```powershell
go test ./internal/workspace -run '^TestDuplicateReviewPublicImports$' -count=1 -v
```

The test reads only the named files and checks their SHA-256 values before use. No public export is included in this repository. A synthetic loopback Discovery test separately checks reconstruction of run ID, ordinal, venue and native type. The three public files are not representative of all research imports or Discovery providers.
