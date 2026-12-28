package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestDecisionRejectsChangedSourceDespiteUnchangedClassification(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	review, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "protocol", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	raw := "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nAB  - First abstract\nDO  - 10.1000/a\nER  -\n" + "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nAB  - Other abstract\nDO  - 10.1000/a\nER  -\n"
	source, err := s.StageSource(ctx, actor, w.ID, review.ReviewID, "stage", "Synthetic", "records.ris", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewCorpus(ctx, actor, w.ID, review.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	refs := preview.DuplicateReview.Groups[0].Members
	_, err = s.RecordDuplicateDecision(ctx, actor, w.ID, review.ReviewID, "decision", DuplicateDecisionInput{PreviewDigest: preview.PreviewDigest, Members: refs, Action: "confirm", Representative: refs[0], Rationale: "Reviewed abstracts"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	changed := strings.Replace(raw, "Other abstract", "Altered abstract", 1)
	if _, err = db.ExecContext(ctx, `UPDATE corpus_sources SET original_bytes=?,sha256=?,byte_size=? WHERE id=?`, []byte(changed), digest([]byte(changed)), len(changed), source.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_records SET abstract='Altered abstract' WHERE source_id=? AND position=2`, source.ID); err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, review.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(current.DecisionResolution.Conflicts) == 0 {
		t.Fatal("changed source accepted as reviewed evidence")
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, review.ReviewID, "accept", current.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("changed source accepted: %v", err)
	}
}

func TestResolvedSnapshotBindsFieldsAndScreening(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	protocol, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "protocol", protocol.ID, protocol.Fingerprint, protocol.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	ris := "TY  - JOUR\nTI  - Preferred title\nAU  - Lee\nPY  - 2024\nJO  - Journal A\nAB  - First abstract\nDO  - 10.1000/a\nER  -\n" + "TY  - JOUR\nTI  - Chosen title\nAU  - Chen\nPY  - 2023\nJO  - Journal B\nAB  - Chosen abstract\nDO  - 10.1000/a\nER  -\n"
	_, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "sources.ris", []byte(ris))
	if err != nil {
		t.Fatal(err)
	}
	empty, err := s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "empty-source", "No records", "empty.ris", []byte("ER  -\n"))
	if err != nil || empty.RecordCount != 0 {
		t.Fatalf("empty source: %+v %v", empty, err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	refs := before.DuplicateReview.Groups[0].Members
	advisory := before.DuplicateReview.Groups[0].TitleAdvisory
	if advisory == nil || advisory.DOI != "10.1000/a" || advisory.Version != "corpus-doi-title-advisory-v1" || advisory.CorpusVersion != corpusParserVersion || len(advisory.Titles) != 2 || advisory.Titles[0].Ref != refs[0] {
		t.Fatalf("missing DOI title advisory and provenance: %+v", advisory)
	}
	decision, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: refs, Action: "confirm", Representative: refs[0], FieldSources: map[string]string{"title": refs[1], "abstract": refs[1]}, Rationale: "Reviewed version differences"})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Group.TitleAdvisory == nil {
		t.Fatal("decision did not preserve title advisory")
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "stale", before.PreviewDigest); !errors.Is(err, ErrCorpusPreviewStale) {
		t.Fatalf("stale acceptance: %v", err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(current.DecisionResolution.Groups) != 1 || current.DecisionResolution.Groups[0].Resolved == nil {
		t.Fatalf("missing resolved preview: %+v", current.DecisionResolution)
	}
	fields := current.DecisionResolution.Groups[0].Resolved
	if fields.Sources["title"] != refs[1] || fields.Sources["year"] != refs[0] || fields.Year == nil || *fields.Year != 2024 || fields.Title == nil || *fields.Title != "Chosen title" {
		t.Fatalf("preview sources: %+v", fields)
	}
	snapshot, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", current.PreviewDigest)
	if err != nil {
		t.Fatalf("reviewed decision acceptance: %v", err)
	}
	if snapshot.Resolution == nil || len(snapshot.Resolution.Sources) != 2 {
		t.Fatalf("missing source binding: %+v", snapshot.Resolution)
	}
	if len(snapshot.Studies) != 1 || snapshot.Studies[0].DisplayAbstract == nil || *snapshot.Studies[0].DisplayAbstract != "Chosen abstract" {
		t.Fatalf("wrong resolved study: %+v", snapshot)
	}
	replay, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", current.PreviewDigest)
	if err != nil || replay.Studies[0].ID != snapshot.Studies[0].ID {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	retry, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "new-accept-key", current.PreviewDigest)
	if err != nil || retry.ID != snapshot.ID || retry.Studies[0].ID != snapshot.Studies[0].ID {
		t.Fatalf("new key retry: %+v %v", retry, err)
	}
	batch, err := s.CreateScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, "batch")
	if err != nil {
		t.Fatal(err)
	}
	replayedBatch, err := s.CreateScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, "batch")
	if err != nil || !reflect.DeepEqual(replayedBatch, batch) {
		t.Fatalf("valid batch retry: %+v %v", replayedBatch, err)
	}
	view, err := s.GetScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "Reviewer", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Studies) != 1 || view.Studies[0].Title == nil || *view.Studies[0].Title != "Chosen title" || view.Studies[0].Year == nil || *view.Studies[0].Year != 2024 {
		t.Fatalf("screening fields: %+v", view.Studies)
	}
	vote, err := s.CastVote(ctx, actor, w.ID, receipt.ReviewID, batch.ID, snapshot.Studies[0].ID, "vote", ScreeningVoteInput{Seat: "Reviewer", Outcome: "INCLUDE"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var batchResponse []byte
	if err = db.QueryRowContext(ctx, `SELECT response FROM screening_requests WHERE actor=? AND operation='create_batch' AND request_key='batch'`, actor).Scan(&batchResponse); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE screening_requests SET response='{}' WHERE actor=? AND operation='create_batch' AND request_key='batch'`, actor); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, "batch"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("corrupt batch receipt accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE screening_requests SET response=? WHERE actor=? AND operation='create_batch' AND request_key='batch'`, batchResponse, actor); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE screening_batches SET created_by='other' WHERE id=?`, batch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, "batch"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("batch replay disagrees with persisted batch: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE screening_batches SET created_by=? WHERE id=?`, batch.CreatedBy, batch.ID); err != nil {
		t.Fatal(err)
	}
	var matching []byte
	var algorithm string
	if err = db.QueryRowContext(ctx, `SELECT matching,dedup_algorithm_version FROM corpus_snapshots WHERE id=?`, snapshot.ID).Scan(&matching, &algorithm); err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err = json.Unmarshal(matching, &stored); err != nil {
		t.Fatal(err)
	}
	resolution := stored["resolution"].(map[string]any)
	groups := resolution["groups"].([]any)
	f := groups[0].(map[string]any)["fields"].(map[string]any)
	f["title"] = "Tampered title"
	tampered, _ := json.Marshal(stored)
	if _, err = db.ExecContext(ctx, `UPDATE corpus_snapshots SET matching=? WHERE id=?`, tampered, snapshot.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("altered fields accepted: %v", err)
	}
	if _, err = s.GetScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "Reviewer", false); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("altered screening accepted: %v", err)
	}
	if _, err = s.CreateScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, "batch"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("batch replay on altered snapshot: %v", err)
	}
	if _, err = s.CastVote(ctx, actor, w.ID, receipt.ReviewID, batch.ID, snapshot.Studies[0].ID, "vote", ScreeningVoteInput{Seat: "Reviewer", Outcome: "INCLUDE"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("replayed vote on altered binding: %v", err)
	}
	if _, err = s.CastVote(ctx, actor, w.ID, receipt.ReviewID, batch.ID, snapshot.Studies[0].ID, "new-vote", ScreeningVoteInput{Seat: "Reviewer", Outcome: "EXCLUDE"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("vote on altered binding: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_snapshots SET matching=?,protocol_fingerprint='sha256:tampered' WHERE id=?`, matching, snapshot.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("altered protocol accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_snapshots SET protocol_fingerprint=? WHERE id=?`, snapshot.ProtocolFingerprint, snapshot.ID); err != nil {
		t.Fatal(err)
	}
	var protocolBytes []byte
	if err = db.QueryRowContext(ctx, `SELECT protocol FROM protocol_versions WHERE review_id=?`, receipt.ReviewID).Scan(&protocolBytes); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE protocol_versions SET protocol=? WHERE review_id=?`, []byte("{}"), receipt.ReviewID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("altered protocol bytes accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE protocol_versions SET protocol=? WHERE review_id=?`, protocolBytes, receipt.ReviewID); err != nil {
		t.Fatal(err)
	}
	var matchingOnly map[string]any
	if err = json.Unmarshal(matching, &matchingOnly); err != nil {
		t.Fatal(err)
	}
	matchingOnly["parser_version"] = "tampered"
	changedMatching, _ := json.Marshal(matchingOnly)
	if _, err = db.ExecContext(ctx, `UPDATE corpus_snapshots SET matching=? WHERE id=?`, changedMatching, snapshot.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("altered matching accepted: %v", err)
	}
	delete(stored, "resolution")
	downgraded, _ := json.Marshal(stored)
	if _, err = db.ExecContext(ctx, `UPDATE corpus_snapshots SET matching=?,dedup_algorithm_version=? WHERE id=?`, downgraded, corpusDedupAlgorithmVersion, snapshot.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("stripped binding accepted: %v", err)
	}
	if _, err = s.GetScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "Reviewer", false); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("stripped screening binding accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_snapshots SET matching=?,dedup_algorithm_version=? WHERE id=?`, matching, algorithm, snapshot.ID); err != nil {
		t.Fatal(err)
	}
	recordID := snapshot.Studies[0].Records[0].ID
	if _, err = db.ExecContext(ctx, `UPDATE corpus_records SET title='Changed' WHERE id=?`, recordID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("altered source record accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_records SET title='Preferred title' WHERE id=?`, recordID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_sources SET original_bytes=? WHERE id=?`, []byte("tampered"), empty.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("empty source corruption accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_sources SET original_bytes=? WHERE id=?`, []byte("ER  -\n"), empty.ID); err != nil {
		t.Fatal(err)
	}
	sourceID := snapshot.Studies[0].Records[0].SourceID
	if _, err = db.ExecContext(ctx, `UPDATE corpus_sources SET original_bytes=? WHERE id=?`, []byte("tampered"), sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "Reviewer", false); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("altered source bytes accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_sources SET original_bytes=? WHERE id=?`, []byte(ris), sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_sources SET parser_version='other' WHERE id=?`, sourceID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("altered parser binding accepted: %v", err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE corpus_sources SET parser_version=? WHERE id=?`, corpusParserVersion, sourceID); err != nil {
		t.Fatal(err)
	}
	view, err = s.GetScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "Reviewer", false)
	if err != nil || view.Studies[0].OwnHead == nil || view.Studies[0].OwnHead.ID != vote.ID {
		t.Fatalf("vote lost after restore: %+v %v", view, err)
	}
	if len(view.Studies[0].FieldSources) != 6 || view.Studies[0].FieldSources[0].Field != "title" || view.Studies[0].FieldSources[0].OccurrenceRef != refs[1] || !view.Studies[0].FieldSources[0].Explicit {
		t.Fatalf("screening field provenance: %+v", view.Studies[0].FieldSources)
	}
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "after", DuplicateDecisionInput{PreviewDigest: current.PreviewDigest, Members: refs, Action: "undo", SupersedesID: decision.ID, Rationale: "Change"}); !errors.Is(err, ErrCorpusAlreadyAccepted) {
		t.Fatalf("accepted snapshot changed: %v", err)
	}
	reopened, err := Open(s.root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	readback, err := reopened.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || readback.Studies[0].ID != snapshot.Studies[0].ID {
		t.Fatalf("readback: %+v %v", readback, err)
	}
	if !strings.HasPrefix(snapshot.Fingerprint, "sha256:") {
		t.Fatalf("fingerprint: %s", snapshot.Fingerprint)
	}
}

func TestResolvedSnapshotKeepSeparatePreservesOccurrences(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	ris := "TY  - JOUR\nTI  - Same title\nAU  - Lee\nPY  - 2024\nDO  - 10.1000/a\nER  -\n"
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "same.ris", []byte(strings.Repeat(ris, 2))); err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	group := before.DuplicateReview.Groups[0]
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "separate", DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: group.Members, Action: "keep_separate", Rationale: "Distinct reports"}); err != nil {
		t.Fatal(err)
	}
	after, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if after.StudyCount != 2 || len(after.Studies) != 2 || after.DecisionResolution.Groups[0].Resolved.Sources["title"] != group.Members[0] {
		t.Fatalf("split preview: %+v", after)
	}
	snapshot, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", after.PreviewDigest)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Studies) != 2 || snapshot.Studies[0].ID == snapshot.Studies[1].ID || snapshot.Studies[0].Records[0].OccurrenceRef == snapshot.Studies[1].Records[0].OccurrenceRef {
		t.Fatalf("split snapshot: %+v", snapshot)
	}
	batch, err := s.CreateScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, "batch")
	if err != nil {
		t.Fatal(err)
	}
	for i, study := range snapshot.Studies {
		if _, err = s.CastVote(ctx, actor, w.ID, receipt.ReviewID, batch.ID, study.ID, fmt.Sprintf("vote-%d", i), ScreeningVoteInput{Seat: "Reviewer", Outcome: "INCLUDE"}); err != nil {
			t.Fatal(err)
		}
	}
	view, err := s.GetScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "Reviewer", false)
	if err != nil || len(view.Studies) != 2 || view.Studies[0].OwnHead == nil || view.Studies[1].OwnHead == nil {
		t.Fatalf("split votes: %+v %v", view, err)
	}
}

func TestResolvedSnapshotConfirmsCandidatePair(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	ris := "TY  - JOUR\nTI  - Candidate study\nAU  - Lee\nPY  - 2024\nER  -\n"
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "candidates.ris", []byte(strings.Repeat(ris, 2))); err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if before.StudyCount != 2 || len(before.DuplicateReview.CandidateComponents) != 1 {
		t.Fatalf("fixture: %+v", before)
	}
	refs := before.DuplicateReview.CandidateComponents[0].Members
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "confirm-pair", DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: refs, Action: "confirm", Representative: refs[1], Rationale: "Same study"}); err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if current.StudyCount != 1 || current.Studies[0].RepresentativeRecordID != before.Studies[1].Records[0].ID {
		t.Fatalf("confirmed preview: %+v", current.Studies)
	}
	snapshot, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", current.PreviewDigest)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Studies) != 1 || len(snapshot.Studies[0].Records) != 2 || snapshot.Studies[0].Rule != "researcher_decision" {
		t.Fatalf("candidate snapshot: %+v", snapshot.Studies)
	}
}

func TestResolvedSnapshotBlocksUntouchedConflictingGroup(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	record := func(title, year, doi string) string {
		return "TY  - JOUR\nTI  - " + title + "\nAU  - Lee\nPY  - " + year + "\nJO  - Journal\nDO  - " + doi + "\nER  -\n"
	}
	ris := record("First study", "2024", "10.1000/a") + record("First study", "2024", "10.1000/a") + record("Second study", "2024", "10.1000/b") + record("Second study", "2025", "10.1000/b")
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "groups.ris", []byte(ris)); err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.DuplicateReview.Groups) != 2 {
		t.Fatalf("fixture groups: %+v", before.DuplicateReview.Groups)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "unreviewed", before.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("unreviewed group accepted: %v", err)
	}
	first := before.DuplicateReview.Groups[0].Members
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "first", DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: first, Action: "confirm", Representative: first[0], Rationale: "First group reviewed"}); err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "blocked", current.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("unreviewed conflicting group accepted: %v", err)
	}
	if len(current.DecisionResolution.Conflicts) == 0 {
		t.Fatal("missing unreviewed-group explanation")
	}
	second := current.DuplicateReview.Groups[1].Members
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "second", DuplicateDecisionInput{PreviewDigest: current.PreviewDigest, Members: second, Action: "keep_separate", Rationale: "Different publication years"}); err != nil {
		t.Fatal(err)
	}
	final, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", final.PreviewDigest); err != nil {
		t.Fatalf("reviewed groups: %v", err)
	}
}

func TestPreviouslyAcceptedUnsafeGroupRemainsStable(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	ris := "TY  - JOUR\nTI  - Older study\nAU  - Lee\nPY  - 2024\nDO  - 10.1000/a\nER  -\n" + "TY  - JOUR\nTI  - Older study\nAU  - Lee\nPY  - 2025\nDO  - 10.1000/a\nER  -\n"
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "stage", "Synthetic", "legacy.ris", []byte(ris)); err != nil {
		t.Fatal(err)
	}
	db, err := s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := loadCorpusRecords(ctx, tx, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	preview, fp, err := matchCorpus(ctx, tx, receipt.ReviewID, receipt.Fingerprint, rows)
	if err != nil {
		t.Fatal(err)
	}
	matching, _ := json.Marshal(preview.CorpusMatching)
	snapshotID := "SNP-old-fixture"
	studyID := "STY-old-fixture"
	now := "2024-01-01T00:00:00Z"
	if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_snapshots(id,review_id,protocol_fingerprint,protocol_version,dedup_algorithm_version,record_count,study_count,fingerprint,created_by,created_at,matching) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, snapshotID, receipt.ReviewID, receipt.Fingerprint, 1, corpusDedupAlgorithmVersion, len(rows), len(preview.Studies), fp, actor, now, matching); err != nil {
		t.Fatal(err)
	}
	study := preview.Studies[0]
	if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_studies(id,snapshot_id,representative_record_id,display_abstract,abstract_from) VALUES(?,?,?,?,?)`, studyID, snapshotID, study.RepresentativeRecordID, nullString(study.DisplayAbstract), study.AbstractFrom); err != nil {
		t.Fatal(err)
	}
	for _, record := range study.Records {
		if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_study_records(snapshot_id,study_id,record_id,rule) VALUES(?,?,?,?)`, snapshotID, studyID, record.ID, study.Rule); err != nil {
			t.Fatal(err)
		}
	}
	if err = appendWorkspaceAudit(ctx, tx, w.ID, actor, "corpus_snapshot", snapshotID, "corpus_accept", map[string]any{"review_id": receipt.ReviewID, "protocol_fingerprint": receipt.Fingerprint, "dedup_algorithm_version": corpusDedupAlgorithmVersion, "fingerprint": fp}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	db.Close()
	before, err := s.GetCorpusSnapshot(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := s.CreateScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, "batch")
	if err != nil {
		t.Fatal(err)
	}
	vote, err := s.CastVote(ctx, actor, w.ID, receipt.ReviewID, batch.ID, studyID, "vote", ScreeningVoteInput{Seat: "Reviewer", Outcome: "INCLUDE"})
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(current.DecisionResolution.Conflicts) == 0 {
		t.Fatal("fixture not classified unsafe")
	}
	retry, err := s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "new-key", current.PreviewDigest)
	if err != nil || !reflect.DeepEqual(retry, before) {
		t.Fatalf("old snapshot changed: %+v %v", retry, err)
	}
	view, err := s.GetScreeningBatch(ctx, actor, w.ID, receipt.ReviewID, batch.ID, "Reviewer", false)
	if err != nil || view.Studies[0].OwnHead == nil || view.Studies[0].OwnHead.ID != vote.ID {
		t.Fatalf("old vote changed: %+v %v", view, err)
	}
}

func TestResolvedSnapshotBlocksChangedConnectedEvidence(t *testing.T) {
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
		return "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - " + doi + "\nER  -\n"
	}
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "first", "First", "first.ris", []byte(strings.Repeat(record("10.1000/a"), 2))); err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	refs := before.DuplicateReview.Groups[0].Members
	decision, err := s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: refs, Action: "confirm", Representative: refs[0], Rationale: "Reviewed original evidence"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "second", "Second", "second.ris", []byte(record("10.1000/b"))); err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "blocked", current.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("changed evidence accepted: %v", err)
	}
	if len(current.DecisionResolution.Conflicts) == 0 {
		t.Fatal("changed evidence not explained")
	}
	_, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "reconfirm", DuplicateDecisionInput{PreviewDigest: current.PreviewDigest, Members: refs, Action: "confirm", Representative: refs[0], SupersedesID: decision.ID, Rationale: "Reviewed connected conflicting DOI"})
	if err != nil {
		t.Fatal(err)
	}
	reviewed, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", reviewed.PreviewDigest); err != nil {
		t.Fatalf("fresh review blocked: %v", err)
	}
}

func TestResolvedSnapshotKeepsDecisionWhenUnrelatedSourceAdded(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	grouped := "TY  - JOUR\nTI  - First study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\nER  -\n"
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "first", "First", "first.ris", []byte(strings.Repeat(grouped, 2))); err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	refs := before.DuplicateReview.Groups[0].Members
	if _, err = s.RecordDuplicateDecision(ctx, actor, w.ID, receipt.ReviewID, "decision", DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: refs, Action: "confirm", Representative: refs[0], Rationale: "Reviewed"}); err != nil {
		t.Fatal(err)
	}
	unrelated := "TY  - JOUR\nTI  - Unrelated article\nAU  - Chen\nPY  - 2020\nER  -\n"
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "second", "Second", "second.ris", []byte(unrelated)); err != nil {
		t.Fatal(err)
	}
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(current.DecisionResolution.Conflicts) != 0 || current.StudyCount != 2 {
		t.Fatalf("unchanged decision invalidated: %+v", current.DecisionResolution)
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", current.PreviewDigest); err != nil {
		t.Fatalf("fresh preview refused: %v", err)
	}
}

func TestLegacyDecisionRequiresReviewAfterLaterSource(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	p, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", p.ID, p.Fingerprint, p.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	ris := "TY  - JOUR\nTI  - First study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\nER  -\n"
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "first", "First", "first.ris", []byte(strings.Repeat(ris, 2))); err != nil {
		t.Fatal(err)
	}
	before, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	group := before.DuplicateReview.Groups[0]
	event := DuplicateDecision{ID: "DDC-legacy-fixture", ReviewID: receipt.ReviewID, Actor: actor, Timestamp: "2024-01-01T00:00:00Z", ProtocolFingerprint: receipt.Fingerprint, ParserVersion: corpusParserVersion, RuleVersion: duplicatePolicyVersion, Group: group, DuplicateDecisionInput: DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: group.Members, Action: "confirm", Representative: group.Members[0], Rationale: "Legacy review"}}
	for _, item := range before.DuplicateReview.Occurrences {
		event.Sources = append(event.Sources, DuplicateDecisionSource{Ref: item.Ref, SourceID: item.SourceID, SourceName: item.SourceName, SourceSHA256: item.SourceSHA256, SourceFormat: item.SourceFormat, Position: item.Position})
	}
	raw, _ := json.Marshal(event)
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		t.Fatal("encode")
	}
	db, err := s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = appendWorkspaceAudit(ctx, tx, w.ID, actor, "duplicate_decision", event.ID, "duplicate_decision", payload); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	db.Close()
	current, err := s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil || len(current.DecisionResolution.Conflicts) != 0 {
		t.Fatalf("legacy decision before new source: %+v %v", current.DecisionResolution, err)
	}
	if _, err = s.StageSource(ctx, actor, w.ID, receipt.ReviewID, "second", "Second", "second.ris", []byte("TY  - JOUR\nTI  - Unrelated\nAU  - Chen\nPY  - 2020\nER  -\n")); err != nil {
		t.Fatal(err)
	}
	current, err = s.PreviewCorpus(ctx, actor, w.ID, receipt.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	if len(current.DecisionResolution.Conflicts) == 0 {
		t.Fatal("legacy evidence not marked stale")
	}
	if _, err = s.AcceptCorpus(ctx, actor, w.ID, receipt.ReviewID, "accept", current.PreviewDigest); !errors.Is(err, ErrCorpusDecisionUnapplied) {
		t.Fatalf("legacy stale decision accepted: %v", err)
	}
}
