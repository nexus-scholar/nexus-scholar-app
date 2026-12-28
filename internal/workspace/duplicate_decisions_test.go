package workspace

import (
	"encoding/json"
	"errors"
	"reflect"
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
	if !strings.HasPrefix(before.PreviewDigest, "sha256:") {
		t.Fatalf("preview digest format: %s", before.PreviewDigest)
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
	db, err := s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	var original []byte
	if err = db.QueryRowContext(ctx, `SELECT response FROM corpus_requests WHERE actor=? AND operation='duplicate_decision' AND request_key=?`, actor, "decision").Scan(&original); err != nil {
		t.Fatal(err)
	}
	for _, response := range []string{`{}`, strings.Replace(string(original), "Same work", "Altered rationale", 1)} {
		if _, err = db.ExecContext(ctx, `UPDATE corpus_requests SET response=? WHERE actor=? AND operation='duplicate_decision' AND request_key=?`, response, actor, "decision"); err != nil {
			t.Fatal(err)
		}
		if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", input); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("tampered receipt accepted: %v", err)
		}
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_requests SET response=? WHERE actor=? AND operation='duplicate_decision' AND request_key=?`, original, actor, "decision"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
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
	staleEdit := input
	staleEdit.SupersedesID = event.ID
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "old-edit", staleEdit); !errors.Is(err, ErrCorpusPreviewStale) {
		t.Fatalf("decision did not stale edit: %v", err)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "old-view", before.PreviewDigest); !errors.Is(err, ErrCorpusPreviewStale) {
		t.Fatalf("decision did not stale preview: %v", err)
	}
	currentDigest := func() string {
		p, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(p.PreviewDigest, "sha256:") {
			t.Fatalf("preview digest format: %s", p.PreviewDigest)
		}
		return p.PreviewDigest
	}
	bad := input
	bad.PreviewDigest = currentDigest()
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
	correction, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "correction", DuplicateDecisionInput{PreviewDigest: currentDigest(), Members: group.Members, Action: "keep_separate", SupersedesID: event.ID, Rationale: "Different versions"})
	if err != nil {
		t.Fatal(err)
	}
	separatePreview, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(separatePreview.DecisionResolution.Groups) != 2 || len(separatePreview.DecisionResolution.Conflicts) != 0 {
		t.Fatalf("separate preview: %+v %v", separatePreview.DecisionResolution, err)
	}
	undo := DuplicateDecisionInput{PreviewDigest: currentDigest(), Members: group.Members, Action: "undo", SupersedesID: correction.ID, Rationale: "Reconsider"}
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
	undo.PreviewDigest = currentDigest()
	undo.SupersedesID = reverted.ID
	secondUndo, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "undo-previous", undo)
	if err != nil || secondUndo.UndoDecisionID != event.ID {
		t.Fatalf("undo prior decision: %+v %v", secondUndo, err)
	}
	historical, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", input)
	if err != nil || historical.ID != event.ID {
		t.Fatalf("historical retry after undo: %+v %v", historical, err)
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
	if err != nil || !strings.HasPrefix(after.PreviewDigest, "sha256:") || after.PreviewDigest == before.PreviewDigest {
		t.Fatalf("preview changed %v", err)
	}
	snapshot, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accepted", after.PreviewDigest)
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
	if len(current.DecisionResolution.Conflicts) != 1 {
		t.Fatalf("changed proposal not reported: %+v", current.DecisionResolution)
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
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", func() string {
		p, e := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
		if e != nil {
			t.Fatal(e)
		}
		return p.PreviewDigest
	}()); err != nil {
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
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", current.PreviewDigest)
	if err != nil || snapshot.Resolution == nil {
		t.Fatalf("reviewed conflict acceptance: %+v %v", snapshot, err)
	}
}

func TestConnectedDecisionRetainsAllDOITitleAdvisories(t *testing.T) {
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
		return "TY  - JOUR\nTI  - " + title + "\nAU  - Lee\nPY  - 2024\nJO  - Journal\n" + doi + "ER  -\n"
	}
	data := record("Shared title", "DO  - 10.1000/a\n") + record("Alternate title A", "DO  - 10.1000/a\n") + record("Shared title", "") + record("Shared title", "DO  - 10.1000/b\n") + record("Alternate title B", "DO  - 10.1000/b\n")
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "test.ris", []byte(data)); err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.DuplicateReview.CandidateComponents) != 1 {
		t.Fatalf("component fixture: %+v", before.DuplicateReview)
	}
	group := before.DuplicateReview.CandidateComponents[0]
	if len(group.TitleAdvisories) != 2 {
		t.Fatalf("component advisory evidence missing: %+v", group)
	}
	for i, doi := range []string{"10.1000/a", "10.1000/b"} {
		advisory := group.TitleAdvisories[i]
		if advisory.DOI != doi || advisory.CorpusVersion != corpusParserVersion || advisory.Version != "corpus-doi-title-advisory-v1" || len(advisory.Titles) != 2 || advisory.Titles[0].Ref == advisory.Titles[1].Ref {
			t.Fatalf("invalid advisory provenance: %+v", advisory)
		}
	}
	event, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: group.Members, Action: "confirm", Representative: group.Members[0], Rationale: "Reviewed both DOI groups"})
	if err != nil || len(event.Group.TitleAdvisories) != 2 {
		t.Fatalf("decision evidence: %+v %v", event, err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", current.PreviewDigest)
	if err != nil || snapshot.Resolution == nil {
		t.Fatalf("accept: %+v %v", snapshot, err)
	}
	if len(snapshot.Resolution.Groups) != 1 || snapshot.Resolution.Groups[0].Fields == nil || snapshot.Resolution.Groups[0].Fields.DecisionID != event.ID {
		t.Fatalf("snapshot does not bind decision: %+v", snapshot.Resolution)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID); err != nil {
		t.Fatal(err)
	}
	history, err := s.ListDuplicateDecisions(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(history) != 1 || !reflect.DeepEqual(history[0].Group.TitleAdvisories, event.Group.TitleAdvisories) {
		t.Fatalf("reopened audit evidence: %+v %v", history, err)
	}
}

func TestDuplicateDecisionUndoRetainsHistoricalConflictEvidence(t *testing.T) {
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
	a := record("DO  - 10.1000/a\n")
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "a.ris", []byte(a+a+record("")+record("DO  - 10.1000/b\n"))); err != nil {
		t.Fatal(err)
	}
	old, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	group := old.DuplicateReview.Groups[0]
	decision, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", DuplicateDecisionInput{PreviewDigest: old.PreviewDigest, Members: group.Members, Action: "keep_separate", Rationale: "conflicting component"})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Connected == nil || len(decision.Sources) != 4 {
		t.Fatalf("fixture missing conflict evidence: %+v", decision)
	}
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage-more", "More", "b.ris", []byte(a)); err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	undo, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "undo", DuplicateDecisionInput{PreviewDigest: current.PreviewDigest, Members: decision.Members, Action: "undo", SupersedesID: decision.ID, Rationale: "proposal changed"})
	if err != nil {
		t.Fatal(err)
	}
	if undo.PriorDecisionID != decision.ID || undo.PriorPreviewDigest != old.PreviewDigest || undo.PreviewDigest != current.PreviewDigest || undo.Group.Reason != "" {
		t.Fatalf("history and current preview conflated: %+v", undo)
	}
	history, err := s.ListDuplicateDecisions(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0].ID != decision.ID || history[0].PreviewDigest != old.PreviewDigest || history[0].Connected == nil || len(history[0].Connected.IdentifierConflicts) != 1 || len(history[0].Sources) != 4 || history[0].Sources[3].Ref != decision.Sources[3].Ref {
		t.Fatalf("historical evidence lost: %+v", history)
	}
}
func TestDecisionPreviewOverlappingAuditedDecisions(t *testing.T) {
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
	a := record("DO  - 10.1000/a\n")
	_, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "a.ris", []byte(a+a+record("")+record("DO  - 10.1000/b\n")))
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "first", DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: before.DuplicateReview.Groups[0].Members, Action: "keep_separate", Rationale: "Different versions"})
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	members := current.DuplicateReview.CandidateComponents[0].Members
	second, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "second", DuplicateDecisionInput{PreviewDigest: current.PreviewDigest, Members: members, Action: "confirm", Representative: members[0], Rationale: "Reviewed"})
	if err != nil {
		t.Fatal(err)
	}
	conflict, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflict.DecisionResolution.Conflicts) == 0 || len(conflict.DecisionResolution.Decisions) != 2 {
		t.Fatalf("overlap not exposed: %+v", conflict.DecisionResolution)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "blocked", conflict.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("acceptance guard: %v", err)
	}
	_, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "undo", DuplicateDecisionInput{PreviewDigest: conflict.PreviewDigest, Members: second.Members, Action: "undo", SupersedesID: second.ID, Rationale: "Resolve overlap"})
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.DecisionResolution.Conflicts) != 0 || len(after.DecisionResolution.Decisions) != 1 || after.DecisionResolution.Decisions[0].ID != first.ID {
		t.Fatalf("undo did not resolve overlap: %+v", after.DecisionResolution)
	}
}
