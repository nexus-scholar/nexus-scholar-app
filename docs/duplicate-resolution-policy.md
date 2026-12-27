# Duplicate resolution policy and first implementation slice

M3.6 aims to reduce duplicate-review effort while the researcher retains authority. The application exposes advisory classifications and reconstructed evidence in the corpus preview. It does not change matching, acceptance, persistence, audit events, study IDs or screening. No automated action or bulk approval is enabled.

## Classification contract

Policy version `nexus-duplicate-policy-v2` evaluates every member of a proposed group together.

- Automatic eligibility requires at least two records, the same syntactically validated DOI on every member, and exact case-folded agreement on title, complete author list, year, venue and publication type. Conflicts among supported DOI, PMID and PII identifiers, multiple DOI values, invalid identifiers, unsupported identifier kinds, incompatible metadata and missing required fields force individual review. PII is compared after trimming and case folding, without asserting a PII validity standard. PMID values must contain digits, leading zeroes are removed, and an all-zero value is rejected. Preserved title, year and abstract alternatives and author lists are compared conservatively; conflicting values require individual review. Differently formatted equivalent dates or author lists may also require individual review. A narrow ASCII surname and initials comparison can explain compatible abbreviated and expanded names, but it always remains individual review because initials do not establish identity. Missing, reordered, corporate, non-Latin and otherwise ambiguous names are never automatically equated by that comparison. Titles are compared after case and whitespace folding only. Word order, punctuation, numbers, signs and qualifiers are retained.
- Bulk-review eligibility requires the same complete metadata agreement and no DOI, PMID or PII conflicts, with at least one member missing a DOI. Eligibility is a suggestion for future explicit researcher approval. It does not merge records.
- All other cases require individual review. A DOI-less bridge cannot conceal conflicting DOI values in other members. Missing metadata is not agreement.
- The classifier produces a rule version and a reason. It does not infer that a publication is the same work from a score. The strict comparisons are provisional and intentionally conservative. Venue aliases, author formatting, publication versions and additional identifiers require further contract work.

These rules are an application proposal. Existing Scholar Corpus v0.1.1 DOI groups do not currently enforce this full metadata check, so they must not be described as satisfying the M3.6 policy. Integration must address conflicts inside existing preview groups before any automatic action is enabled.

## Metadata coverage and advisory preview

Synthetic RIS and NBIB parsing tests confirm that Corpus preserves the supplied venue fields and RIS TY or NBIB PT publication types, and NBIB PII in identifiers. Coverage varies by source and record. The existing application stores the complete identifier list but its matching input reconstructs records without Corpus fields and publication types. Structured Discovery preserves the complete normalized record in frozen source JSON, including venue and native type, but its current Corpus mapping passes type only and does not map venue into Corpus fields. Only the known RIS abstract-continuation recovery diagnostic is non-blocking for identity assessment. Its evidence remains visible. Unknown and other diagnostics block eligibility. Conflicting identifiers from the full connected group are reported alongside other reasons. The advisory preview now reconstructs full uploaded records and record diagnostics from verified original bytes. It also maps the frozen Discovery venue and native type for assessment and retains the original Discovery occurrence. The existing matching and acceptance inputs remain unchanged. Projected scalar values alone are insufficient to detect conflicting source fields. Advisory assessments do not authorize actions. Cross-source publication type vocabularies may differ and strict comparison can route valid matches to individual review.

Existing Corpus groups are proposals. The advisory preview evaluates every member of each proposed group under this policy. Conflicts and insufficient evidence must go to individual review, including conflicts inside an existing group and across a proposed transitive union. Accepted snapshots and screening bindings must never be silently changed.

## Remaining implementation

1. Define a reviewable pre-acceptance resolution model with researcher confirmation, keep-separate, representative and field-source selection. Detect conflicts across all proposed group members.
2. Store append-only actions with actor, timestamp, rule version, evidence, rationale, source references, and model and version when applicable. Define idempotency, concurrent edits, batch exclusions and reversible undo.
3. Bind the resulting resolutions and field sources to a fresh preview digest and snapshot fingerprint. Keep stale acceptance and receipt replay meaningful.
4. Define a safe boundary for already accepted snapshots and screening votes. Do not silently reassign votes or regenerate identities.
5. Add UI controls in the existing workflow and test mixed batches, undo, provenance, replay, stale views and screening. Evaluate behavior with real researcher oversight before enabling it.

No external AI is used. Any later AI suggestion needs explicit model provenance and researcher control.

## Evaluation

Use independently labeled synthetic or redistributable record groups, including true duplicates, near matches, versions, missing metadata, conflicting identifiers and bridge cases. Record the number of individual reviews and batch actions actually performed under each workflow. Compare automatic and researcher-approved groupings against the labels and report incorrect merges and splits. Report fixture provenance, label uncertainty and denominators. The present tests verify selected classifications only. They do not measure review effort, decision quality, false-positive rates or time saved.
