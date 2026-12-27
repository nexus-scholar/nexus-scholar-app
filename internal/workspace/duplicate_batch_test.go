package workspace

import (
	"errors"
	"testing"
)

func TestBatchPreviewExcludesUnsafeAndOverlappingGroups(t *testing.T) {
	preview := CorpusPreview{PreviewDigest: "sha256:view", DuplicateReview: &DuplicateReviewPreview{Groups: []DuplicateReviewGroup{
		{Members: []string{"a", "b"}, Disposition: DuplicateAutomatic, Reason: "same DOI"},
		{Members: []string{"c", "d"}, Disposition: DuplicateIndividualReview, Reason: "conflicting year"},
		{Members: []string{"e", "f"}, Disposition: DuplicateBulkReview, Reason: "consistent fields"},
	}, CandidateComponents: []DuplicateReviewGroup{{Members: []string{"e", "f", "g"}, Disposition: DuplicateBulkReview, Reason: "consistent fields"}}}, DecisionResolution: &DecisionResolutionPreview{}}
	result := buildDuplicateBatchPreview(preview)
	if len(result.Eligible) != 1 || len(result.Eligible[0].Members) != 2 || result.Eligible[0].Members[0] != "a" || len(result.Excluded) != 3 {
		t.Fatalf("unexpected batch preview: %+v", result)
	}
	preview.DuplicateReview.CandidateListIncomplete = true
	result = buildDuplicateBatchPreview(preview)
	if len(result.Eligible) != 0 || len(result.Excluded) != 4 {
		t.Fatalf("truncation allowed: %+v", result)
	}
}

func TestBatchApprovalIsAtomicReplayableAndReversible(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	record := func(title, doi string) string {
		return "TY  - JOUR\nTI  - " + title + "\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - " + doi + "\nER  -\n"
	}
	raw := record("First", "10.1000/a") + record("First", "10.1000/a") + record("Second", "10.1000/b") + record("Second", "10.1000/b")
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "groups.ris", []byte(raw)); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(preview.Eligible) != 2 {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	selections := []DuplicateBatchSelection{{Members: preview.Eligible[0].Members, Representative: preview.Eligible[0].Members[0]}, {Members: preview.Eligible[1].Members, Representative: "missing"}}
	input := DuplicateBatchInput{PreviewDigest: preview.PreviewDigest, Decisions: selections, Rationale: "Reviewed both groups"}
	if _, err = s.RecordDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, "invalid", input); err == nil {
		t.Fatal("invalid batch accepted")
	}
	history, err := s.ListDuplicateDecisions(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(history) != 0 {
		t.Fatalf("partial batch: %+v %v", history, err)
	}
	input.Decisions[1].Representative = input.Decisions[1].Members[0]
	batch, err := s.RecordDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, "batch", input)
	if err != nil || len(batch.Decisions) != 2 {
		t.Fatalf("record: %+v %v", batch, err)
	}
	if _, err = s.RecordDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, "stale-new-key", input); !errors.Is(err, ErrCorpusPreviewStale) {
		t.Fatalf("stale batch preview accepted: %v", err)
	}
	replay, err := s.RecordDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, "batch", input)
	if err != nil || replay.ID != batch.ID {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	summaries, err := s.ListDuplicateBatches(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(summaries) != 1 || !summaries[0].CanUndo {
		t.Fatalf("batch list: %+v %v", summaries, err)
	}
	if _, err = s.ListDuplicateBatches(ctx, "other-actor", w.ID, receipt.ReviewID); err == nil {
		t.Fatal("cross-actor batch access")
	}
	db, err := s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	var original []byte
	if err = db.QueryRowContext(ctx, `SELECT response FROM corpus_requests WHERE actor=? AND operation='duplicate_batch' AND request_key='batch'`, actor).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_requests SET response='{}' WHERE actor=? AND operation='duplicate_batch' AND request_key='batch'`, actor); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RecordDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, "batch", input); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("corrupt batch receipt accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_requests SET response=? WHERE actor=? AND operation='duplicate_batch' AND request_key='batch'`, original, actor); err != nil {
		t.Fatal(err)
	}
	db.Close()
	stale, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	undo, err := s.UndoDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "undo", DuplicateBatchUndoInput{PreviewDigest: stale.PreviewDigest, Rationale: "Reconsider both"})
	if err != nil || len(undo.Decisions) != 2 {
		t.Fatalf("undo: %+v %v", undo, err)
	}
	history, err = s.ListDuplicateDecisions(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(history) != 4 {
		t.Fatalf("audit history: %+v %v", history, err)
	}
	replayUndo, err := s.UndoDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "undo", DuplicateBatchUndoInput{PreviewDigest: stale.PreviewDigest, Rationale: "Reconsider both"})
	if err != nil || replayUndo.ID != undo.ID {
		t.Fatalf("undo replay: %+v %v", replayUndo, err)
	}
	summaries, err = s.ListDuplicateBatches(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(summaries) != 1 || summaries[0].CanUndo || summaries[0].UndoReason != "this batch was undone" {
		t.Fatalf("undo status: %+v %v", summaries, err)
	}
	fresh, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.UndoDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "undo-again", DuplicateBatchUndoInput{PreviewDigest: fresh.PreviewDigest, Rationale: "Again"}); err == nil {
		t.Fatal("second undo accepted")
	}
}

func TestBatchDecisionsBindAcceptedSnapshot(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	review, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	raw := "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\nER  -\n"
	if _, err = s.StageSource(ctx, actor, w.ID, review.ReviewID, "stage", "Synthetic", "group.ris", []byte(raw+raw)); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewDuplicateBatch(ctx, actor, w.ID, review.ReviewID)
	if err != nil || len(preview.Eligible) != 1 {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	group := preview.Eligible[0]
	decision, err := s.RecordDuplicateBatch(ctx, actor, w.ID, review.ReviewID, "batch", DuplicateBatchInput{PreviewDigest: preview.PreviewDigest, Decisions: []DuplicateBatchSelection{{Members: group.Members, Representative: group.Members[0]}}, Rationale: "Reviewed"})
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, review.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.AcceptCorpus(ctx, actor, w.ID, review.ReviewID, "accept", current.PreviewDigest)
	if err != nil || len(snapshot.Studies) != 1 {
		t.Fatalf("snapshot: %+v %v", snapshot, err)
	}
	if snapshot.Studies[0].Rule != "researcher_decision" {
		t.Fatalf("decision not bound: %+v", snapshot.Studies[0])
	}
	screening, err := s.CreateScreeningBatch(ctx, actor, w.ID, review.ReviewID, "screening")
	if err != nil {
		t.Fatal(err)
	}
	voteInput := ScreeningVoteInput{Seat: "Reviewer", Outcome: "INCLUDE"}
	vote, err := s.CastVote(ctx, actor, w.ID, review.ReviewID, screening.ID, snapshot.Studies[0].ID, "vote", voteInput)
	if err != nil {
		t.Fatal(err)
	}
	replayedVote, err := s.CastVote(ctx, actor, w.ID, review.ReviewID, screening.ID, snapshot.Studies[0].ID, "vote", voteInput)
	if err != nil || replayedVote.ID != vote.ID {
		t.Fatalf("vote replay: %+v %v", replayedVote, err)
	}
	if _, err = s.UndoDuplicateBatch(ctx, actor, w.ID, review.ReviewID, decision.ID, "undo", DuplicateBatchUndoInput{PreviewDigest: current.PreviewDigest, Rationale: "Too late"}); !errors.Is(err, ErrCorpusAlreadyAccepted) {
		t.Fatalf("undo after acceptance: %v", err)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, review.ReviewID); err != nil {
		t.Fatal(err)
	}
}

func TestBatchUndoRejectsChangedChildWithoutPartialReversal(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	record := func(title, doi string) string {
		return "TY  - JOUR\nTI  - " + title + "\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - " + doi + "\nER  -\n"
	}
	raw := record("First", "10.1000/a") + record("First", "10.1000/a") + record("Second", "10.1000/b") + record("Second", "10.1000/b")
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "groups.ris", []byte(raw)); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(preview.Eligible) != 2 {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	input := DuplicateBatchInput{PreviewDigest: preview.PreviewDigest, Rationale: "Reviewed", Decisions: []DuplicateBatchSelection{{Members: preview.Eligible[0].Members, Representative: preview.Eligible[0].Members[0]}, {Members: preview.Eligible[1].Members, Representative: preview.Eligible[1].Members[0]}}}
	batch, err := s.RecordDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, "batch", input)
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "correct", DuplicateDecisionInput{PreviewDigest: current.PreviewDigest, Members: batch.Decisions[0].Members, Action: "keep_separate", SupersedesID: batch.Decisions[0].ID, Rationale: "Correction"})
	if err != nil {
		t.Fatal(err)
	}
	current, err = s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.UndoDuplicateBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "undo", DuplicateBatchUndoInput{PreviewDigest: current.PreviewDigest, Rationale: "Reconsider"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("partial undo not rejected: %v", err)
	}
	history, err := s.ListDuplicateDecisions(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(history) != 3 {
		t.Fatalf("partial history: %+v %v", history, err)
	}
	summaries, err := s.ListDuplicateBatches(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(summaries) != 1 || summaries[0].CanUndo || summaries[0].UndoReason != "one or more decisions have changed; undo them individually" {
		t.Fatalf("mixed batch incorrectly reversible: %+v %v", summaries, err)
	}
}
