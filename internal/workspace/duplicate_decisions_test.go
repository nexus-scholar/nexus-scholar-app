package workspace

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDuplicateDecisionHistoryAndUndo(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	preview, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "approve", preview.ID, preview.Fingerprint, preview.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	raw := "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\nER  -\n"
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "a.ris", []byte(strings.Repeat(raw, 2))); err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	group := before.DuplicateReview.Groups[0]
	input := DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: group.Members, Action: "confirm", Representative: group.Members[0], FieldSources: map[string]string{"title": group.Members[0]}, Rationale: "Same work"}
	event, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", input)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", input)
	if err != nil || event.ID != replay.ID {
		t.Fatalf("replay %v", err)
	}
	altered := input
	altered.Rationale = "Changed"
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", altered); !errors.Is(err, ErrConflict) {
		t.Fatalf("idempotency conflict: %v", err)
	}
	if _, err = s.ListDuplicateDecisions(ctx, "other-actor", w.ID, receipt.ReviewID); err == nil {
		t.Fatal("cross-actor history access")
	}
	history, err := s.ListDuplicateDecisions(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(history) != 1 {
		t.Fatalf("history %v %v", history, err)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "blocked", before.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("unapplied decision allowed acceptance: %v", err)
	}
	bad := input
	bad.SupersedesID = event.ID
	bad.FieldSources = map[string]string{"abstract": group.Members[0]}
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "bad-field", bad); err == nil {
		t.Fatal("missing field source accepted")
	}
	stale := input
	stale.PreviewDigest = "sha256:stale"
	stale.SupersedesID = event.ID
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "stale", stale); !errors.Is(err, ErrCorpusPreviewStale) {
		t.Fatalf("stale decision: %v", err)
	}
	correction, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "correction", DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: group.Members, Action: "keep_separate", SupersedesID: event.ID, Rationale: "Different versions"})
	if err != nil {
		t.Fatal(err)
	}
	undo := DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: group.Members, Action: "undo", SupersedesID: correction.ID, Rationale: "Reconsider"}
	reverted, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "undo", undo)
	if err != nil {
		t.Fatal(err)
	}
	if reverted.SupersedesID != correction.ID || reverted.UndoDecisionID != correction.ID {
		t.Fatal("undo did not bind its parent")
	}
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "undo-again", undo); err == nil {
		t.Fatal("stale undo allowed")
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "still-blocked", before.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("undo failed to restore earlier decision: %v", err)
	}
	undo.SupersedesID = reverted.ID
	secondUndo, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "undo-previous", undo)
	if err != nil || secondUndo.UndoDecisionID != event.ID {
		t.Fatalf("undo prior decision: %+v %v", secondUndo, err)
	}
	history, err = s.ListDuplicateDecisions(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(history) != 4 {
		t.Fatalf("history %v %v", history, err)
	}
	if _, err = s.VerifyAudit(ctx, actor, w.ID); err != nil {
		t.Fatalf("audit: %v", err)
	}
	reopened, err := Open(s.root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	persisted, err := reopened.ListDuplicateDecisions(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(persisted) != 4 || persisted[3].UndoDecisionID != event.ID {
		t.Fatalf("reopened history %+v %v", persisted, err)
	}
	after, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || after.PreviewDigest != before.PreviewDigest {
		t.Fatalf("preview changed %v", err)
	}
	snapshot, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accepted", before.PreviewDigest)
	if err != nil {
		t.Fatalf("accept after undo: %v", err)
	}
	replayed, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", input)
	if err != nil || replayed.ID != event.ID {
		t.Fatalf("replay after acceptance: %+v %v", replayed, err)
	}
	batch, err := s.CreateScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, "batch")
	if err != nil {
		t.Fatal(err)
	}
	vote, err := s.CastVote(ctx, actor, w.ID, receipt.ReviewID, batch.ID, snapshot.Studies[0].ID, "vote", ScreeningVoteInput{Seat: "Reviewer", Outcome: "INCLUDE"})
	if err != nil {
		t.Fatal(err)
	}
	fresh := input
	fresh.SupersedesID = secondUndo.ID
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "after-accept", fresh); !errors.Is(err, ErrCorpusAlreadyAccepted) {
		t.Fatalf("accepted review changed: %v", err)
	}
	view, err := s.GetScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "Reviewer", false)
	if err != nil || view.Studies[0].OwnHead == nil || view.Studies[0].OwnHead.ID != vote.ID {
		t.Fatalf("vote changed: %+v %v", view, err)
	}
	out, _ := json.Marshal(history)
	if !strings.Contains(string(out), "Same work") {
		t.Fatal("lost rationale")
	}
}
func TestDuplicateDecisionUndoAfterProposalChanges(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	ris := "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\nER  -\n"
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "source-1", "First", "first.ris", []byte(strings.Repeat(ris, 2))); err != nil {
		t.Fatal(err)
	}
	old, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	decision, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", DuplicateDecisionInput{PreviewDigest: old.PreviewDigest, Members: old.DuplicateReview.Groups[0].Members, Action: "keep_separate", Rationale: "Distinct"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "source-2", "Second", "second.ris", []byte(ris)); err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if current.PreviewDigest == old.PreviewDigest || len(current.DuplicateReview.Groups[0].Members) != 3 {
		t.Fatal("fixture did not change group")
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "stale", old.PreviewDigest); !errors.Is(err, ErrCorpusPreviewStale) {
		t.Fatalf("old preview: %v", err)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "unapplied", current.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("lost decision: %v", err)
	}
	_, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "undo", DuplicateDecisionInput{PreviewDigest: current.PreviewDigest, Members: decision.Members, Action: "undo", SupersedesID: decision.ID, Rationale: "Changed proposal"})
	if err != nil {
		t.Fatalf("undo after proposal change: %v", err)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", current.PreviewDigest); err != nil {
		t.Fatalf("acceptance after undo: %v", err)
	}
}
func TestDuplicateDecisionRetainsConflictingEvidence(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	record := func(doi string) string {
		return "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\n" + doi + "ER  -\n"
	}
	data := record("DO  - 10.1000/a\n") + record("") + record("DO  - 10.1000/b\n")
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "test.ris", []byte(data)); err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	group := before.DuplicateReview.CandidateComponents[0]
	input := DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: group.Members, Action: "confirm", Representative: group.Members[0], FieldSources: map[string]string{"title": group.Members[0]}, Rationale: "Individually reviewed conflicting identifiers"}
	event, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", input)
	if err != nil {
		t.Fatal(err)
	}
	if event.Group.Disposition != DuplicateIndividualReview || len(event.Group.IdentifierConflicts) != 1 || len(event.Group.IdentifierConflicts[0].Values) != 2 || len(event.Sources) != 3 || event.ProtocolFingerprint != receipt.Fingerprint || event.ParserVersion != corpusParserVersion {
		t.Fatalf("evidence: %+v", event)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", before.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("unapplied confirm accepted: %v", err)
	}
}
