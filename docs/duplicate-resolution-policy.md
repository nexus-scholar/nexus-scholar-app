# Duplicate resolution policy and first implementation slice

M3.6 aims to reduce duplicate-review effort while the researcher retains authority. This branch adds an advisory classifier and synthetic tests. It does not change matching, corpus preview, acceptance, persistence, audit events, study IDs or screening. No automated action or bulk approval is enabled.

## Classification contract

Policy version `nexus-duplicate-policy-v1` evaluates every member of a proposed group together.

- Automatic eligibility requires at least two records, the same syntactically validated DOI on every member, and exact case-folded agreement on title, first author, year, venue and publication type. PMID conflicts, multiple DOI values, invalid identifiers, incompatible metadata and missing required fields force individual review.
- Bulk-review eligibility requires the same complete metadata agreement and no identifier conflicts, with at least one member missing a DOI. Eligibility is a suggestion for future explicit researcher approval. It does not merge records.
- All other cases require individual review. A DOI-less bridge cannot conceal conflicting DOI values in other members. Missing metadata is not agreement.
- The classifier produces a rule version and a reason. It does not infer that a publication is the same work from a score. The strict comparisons are provisional and intentionally conservative. Venue aliases, author formatting, publication versions and additional identifiers require further contract work.

These rules are an application proposal. Existing Scholar Corpus v0.1.1 DOI groups do not currently enforce this full metadata check, so they must not be described as satisfying the M3.6 policy. Integration must address conflicts inside existing preview groups before any automatic action is enabled.

## Remaining implementation

1. Define a reviewable pre-acceptance resolution model with researcher confirmation, keep-separate, representative and field-source selection. Detect conflicts across all proposed group members.
2. Store append-only actions with actor, timestamp, rule version, evidence, rationale, source references, and model and version when applicable. Define idempotency, concurrent edits, batch exclusions and reversible undo.
3. Bind the resulting resolutions and field sources to a fresh preview digest and snapshot fingerprint. Keep stale acceptance and receipt replay meaningful.
4. Define a safe boundary for already accepted snapshots and screening votes. Do not silently reassign votes or regenerate identities.
5. Add UI controls in the existing workflow and test mixed batches, undo, provenance, replay, stale views and screening. Evaluate behavior with real researcher oversight before enabling it.

No external AI is used. Any later AI suggestion needs explicit model provenance and researcher control.

## Evaluation

Use independently labeled synthetic or redistributable record groups, including true duplicates, near matches, versions, missing metadata, conflicting identifiers and bridge cases. Record the number of individual reviews and batch actions actually performed under each workflow. Compare automatic and researcher-approved groupings against the labels and report incorrect merges and splits. Report fixture provenance, label uncertainty and denominators. The present tests verify selected classifications only. They do not measure review effort, decision quality, false-positive rates or time saved.
