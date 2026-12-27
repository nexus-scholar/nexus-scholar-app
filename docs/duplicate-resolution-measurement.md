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

## M3.6-A comparison

The baseline was rerun from application commit `0a1fa3e677e7522028bd2514dc381deb3af88cde` using the same three SHA-256-verified inputs and one synthetic review. The updated advisory rule is `nexus-duplicate-policy-v2`. The underlying Corpus parser, grouping and source inputs were unchanged.

| Measure | Baseline v1 | Advisory v2 |
|---|---:|---:|
| Source occurrences | 440 | 440 |
| Proposed studies | 359 | 359 |
| Non-singleton groups | 81 | 81 |
| Candidate pairs | 0 | 0 |
| Individual-review groups | 81 | 81 |
| Automatic-eligible groups | 0 | 0 |
| Bulk-review-eligible groups | 0 | 0 |
| Primary reason, literal source author lists differ | 80 | 53 |
| Primary reason, author lists differ across records | 0 | 26 |
| Primary reason, compatible initials but ambiguous identity | 0 | 0 |
| Primary reason, conflicting PII | 0 | 2 |
| Primary reason, RIS abstract continuation diagnostic | 1 | 0 |

Primary reasons are mutually exclusive reporting categories. V2 also reports all conflicting supported identifiers across the connected group, even when a separate reason already requires individual review. The two groups with differing PII remain unadjudicated. The previous rule returned earlier on author or diagnostic evidence, so this difference does not establish newly occurring source conflicts.

Across 440 occurrences, 0 had missing or conflicting venue, 5 had missing or conflicting publication type, 0 had missing authors and 0 had missing year under the current checks. These are occurrence-level counts and can overlap. The preview retained 1 record-level abstract-continuation recovery diagnostic and 100 other record-level diagnostics. Only the specifically recognized abstract-continuation diagnostic is non-blocking. All other and unknown diagnostics still require individual review.

Both AU and FAU lists occurred in 104 of 104 PubMed records and differed literally in all 104. V2 recognizes a narrow ASCII surname and initials pattern as compatible but explicitly ambiguous, rather than treating it as person identity. It does not upgrade such records for automatic or bulk action. The 26 groups whose primary reason is now author-list differences across records were previously reported as initials ambiguity before the additional group-level comparison. These are comparisons of recorded names, not independently adjudicated identity judgments. These files contain no labeled truth, so there is no measured false-merge rate, recall, researcher effort or time saving.
