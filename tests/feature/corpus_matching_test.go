package feature_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"app/internal/workspace"
	"github.com/nexus-scholar/scholar-corpus/corpus"
	"github.com/nexus-scholar/scholar-discovery/discovery"
)

const (
	compatDedupVersion = "corpus-match-v1"
	compatSharedDOI    = "10.1000/compat-shared"
	compatNBIB         = "PMID- 41000001\nTI  - Uploaded DOI title\nFAU - Rossi, M.\nDP  - 2024\n" +
		"AID - 10.1000/COMPAT-SHARED [doi]\nPT  - Journal Article\n\n" +
		"PMID- 41000002\nTI  - Canopy segmentation.\nFAU - Lee, Morgan\nDP  - 2023\n" +
		"AB  - Uploaded weak-match abstract.\nPT  - Journal Article\n"
)

func TestResearchCorpusMatchingAndScreening(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	actor, err := store.LocalActor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.Create(ctx, actor, "corpus-compat-workspace", "Corpus compatibility")
	if err != nil {
		t.Fatal(err)
	}
	reviewID, protocol, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "corpus-compat")
	year := 2024
	store.SetDiscoveryProviders(discoveryHTTPRegistry(
		discovery.Record{ProviderID: "exact-doi", Title: "Discovery DOI title", Authors: []string{"Rossi, Marco"},
			Year: &year, DOI: compatSharedDOI, Abstract: "Discovery DOI abstract.", OpenAccess: new(false), Venue: "Field Studies", Type: "research-letter", URL: "https://example.org/one", Metadata: map[string]map[string]string{"openalex": {"source": "journal"}}},
		discovery.Record{ProviderID: "weak-match", Title: "CANOPY SEGMENTATION", Authors: []string{"Lee, Avery"},
			Year: &year, Abstract: "Discovery weak-match abstract.", OpenAccess: new(true)},
	))
	h := startResearchHTTP(t, store, actor)
	h.login(t)
	workspaceBase := "/api/v1/research/workspaces/" + ws.ID
	corpusBase := workspaceBase + "/reviews/" + reviewID + "/corpus"

	read := func(path string, target any) {
		t.Helper()
		status, body := h.request(t, http.MethodGet, path, "", headersFor(h, t))
		requireCorpusCompatResponse(t, http.StatusOK, status, body, target)
	}
	post := func(path, key string, payload any) (int, []byte) {
		t.Helper()
		headers := headersFor(h, t)
		headers["Idempotency-Key"] = key
		headers["Content-Type"] = "application/json"
		return h.request(t, http.MethodPost, path, string(mustJSON(payload)), headers)
	}

	status, body := h.stageCorpus(t, corpusBase+"/sources", "stage-upload", "NBIB upload", "upload.nbib", []byte(compatNBIB))
	var upload workspace.CorpusSource
	requireCorpusCompatResponse(t, http.StatusCreated, status, body, &upload)
	var uploadPreview workspace.CorpusPreview
	read(corpusBase+"/preview", &uploadPreview)

	discoveryRuns := workspaceBase + "/discovery/runs"
	status, body = post(discoveryRuns, "start-harvest", map[string]any{
		"scope": map[string]string{"kind": "review", "id": reviewID}, "purpose": discovery.PurposeHarvest,
	})
	var run workspace.DiscoveryRun
	requireCorpusCompatResponse(t, http.StatusAccepted, status, body, &run)
	run = h.waitForRun(t, discoveryRuns+"/"+run.ID, func(run workspace.DiscoveryRun) bool {
		return run.Status != workspace.RunRunning
	})
	if run.Status != discovery.RunSucceeded || run.ScopeDigest != protocol || run.RecordCount != 2 {
		t.Fatalf("unexpected confirmed-review harvest: %+v", run)
	}
	status, body = post(corpusBase+"/discovery-runs", "stage-harvest", map[string]string{"discovery_run_id": run.ID})
	var harvest workspace.CorpusSource
	requireCorpusCompatResponse(t, http.StatusCreated, status, body, &harvest)
	if upload.StagingSeq != 1 || harvest.StagingSeq != 2 || harvest.DiscoveryRunID != run.ID ||
		len(upload.Records) != 2 || len(harvest.Records) != 2 || len(upload.Diagnostics)+len(harvest.Diagnostics) != 0 {
		t.Fatalf("unexpected staging lineage: upload=%+v harvest=%+v", upload, harvest)
	}

	if harvest.Records[0].Discovery == nil || harvest.Records[1].Discovery == nil {
		t.Fatal("missing Discovery provenance")
	}
	closed, open := harvest.Records[0].Discovery.Record, harvest.Records[1].Discovery.Record
	if closed.OpenAccess == nil || *closed.OpenAccess || open.OpenAccess == nil || !*open.OpenAccess || closed.Venue != "Field Studies" || closed.Type != "research-letter" || closed.URL != "https://example.org/one" || closed.Metadata["openalex"]["source"] != "journal" {
		t.Fatalf("structured metadata: %+v %+v", closed, open)
	}

	var preview workspace.CorpusPreview
	read(corpusBase+"/preview", &preview)
	doiStudy := workspace.CorpusStudy{AbstractFrom: harvest.Records[0].OccurrenceRef,
		RepresentativeRecordID: upload.Records[0].ID, DisplayAbstract: harvest.Records[0].Abstract,
		Rule: "doi", Records: []workspace.CorpusRecord{upload.Records[0], harvest.Records[0]},
	}
	weakStudy := workspace.CorpusStudy{AbstractFrom: upload.Records[1].OccurrenceRef,
		RepresentativeRecordID: upload.Records[1].ID, DisplayAbstract: upload.Records[1].Abstract,
		Rule: "singleton", Records: []workspace.CorpusRecord{upload.Records[1]},
	}
	third := workspace.CorpusStudy{RepresentativeRecordID: harvest.Records[1].ID, AbstractFrom: harvest.Records[1].OccurrenceRef, DisplayAbstract: harvest.Records[1].Abstract, Rule: "singleton", Records: []workspace.CorpusRecord{harvest.Records[1]}}
	expectedStudies := []workspace.CorpusStudy{doiStudy, weakStudy, third}
	records := append(slices.Clone(upload.Records), harvest.Records...)
	wantGroups := []corpus.Group{
		{Members: []string{records[0].OccurrenceRef, records[2].OccurrenceRef}, Representative: records[0].OccurrenceRef, Rule: corpus.RuleDOI,
			DOI: compatSharedDOI, DisplayAbstract: "Discovery DOI abstract.", AbstractFrom: records[2].OccurrenceRef},
		{Members: []string{records[1].OccurrenceRef}, Representative: records[1].OccurrenceRef, Rule: corpus.RuleSingleton,
			DisplayAbstract: "Uploaded weak-match abstract.", AbstractFrom: records[1].OccurrenceRef},
		{Members: []string{records[3].OccurrenceRef}, Representative: records[3].OccurrenceRef, Rule: corpus.RuleSingleton,
			DisplayAbstract: "Discovery weak-match abstract.", AbstractFrom: records[3].OccurrenceRef},
	}
	wantCandidate := workspace.CorpusCandidate{Conflicts: []string{}, Left: records[1].OccurrenceRef, Right: records[3].OccurrenceRef,
		Evidence: []workspace.CorpusEvidence{{Rule: corpus.RuleTitleAuthorYear, Title: "canopy segmentation", FirstAuthor: "lee", YearDelta: 1}}}

	matching := workspace.CorpusMatching{ParserVersion: "github.com/nexus-scholar/scholar-corpus@v0.2.0", MatchProfile: compatDedupVersion, MaxCandidates: 10000, Candidates: []workspace.CorpusCandidate{wantCandidate}}
	if !reflect.DeepEqual(preview.CorpusMatching, matching) {
		t.Fatalf("matching evidence: %+v", preview.CorpusMatching)
	}
	manifest := [][]any{{1, upload.FileName, "nbib", upload.SHA256}, {2, harvest.FileName, "discovery", harvest.SHA256}}
	expectedFingerprint := "sha256:" + compatSHA(mustJSON([]any{"nexus-corpus-v1", protocol, manifest, matching, wantGroups}))
	basePreviewDigest := "sha256:" + compatSHA(mustJSON([]any{reviewID, expectedFingerprint, expectedStudies}))
	expectedPreviewDigest := "sha256:" + compatSHA(mustJSON(struct {
		Version   string   `json:"version"`
		Policy    string   `json:"policy"`
		Base      string   `json:"base"`
		Decisions []string `json:"decisions"`
	}{"nexus-corpus-resolution-v1", "nexus-duplicate-policy-v2", basePreviewDigest, []string{}}))
	if preview.RecordCount != 4 || preview.StudyCount != 3 || preview.PreviewDigest != expectedPreviewDigest ||
		!reflect.DeepEqual(preview.Studies, expectedStudies) {
		t.Fatalf("Nexus preview changed: got %+v, expected digest %s and studies %+v", preview, expectedPreviewDigest, expectedStudies)
	}
	if doiStudy.DisplayAbstract == nil || *doiStudy.DisplayAbstract != "Discovery DOI abstract." ||
		weakStudy.DisplayAbstract == nil || *weakStudy.DisplayAbstract != "Uploaded weak-match abstract." {
		t.Fatalf("preview abstract sources changed: DOI=%v weak=%v", doiStudy.DisplayAbstract, weakStudy.DisplayAbstract)
	}

	status, body = post(corpusBase+"/accept", "stale-accept", map[string]string{"preview_digest": uploadPreview.PreviewDigest})
	if status != http.StatusConflict || !bytes.Contains(body, []byte("CORPUS_PREVIEW_STALE")) {
		t.Fatalf("accepting a preview from before the harvest: %d %s", status, body)
	}
	status, body = h.request(t, http.MethodGet, corpusBase+"/snapshot", "", headersFor(h, t))
	if status != http.StatusNotFound || !bytes.Contains(body, []byte("CORPUS_NOT_ACCEPTED")) {
		t.Fatalf("stale preview created an accepted snapshot: %d %s", status, body)
	}

	preview = reviewUnsafeGroups(t, store, actor, ws.ID, reviewID)
	expectedStudies = preview.Studies
	payload := map[string]string{"preview_digest": preview.PreviewDigest}
	status, body = post(corpusBase+"/accept", "accept", payload)
	var snapshot workspace.CorpusSnapshot
	requireCorpusCompatResponse(t, http.StatusCreated, status, body, &snapshot)
	if !reflect.DeepEqual(snapshot.CorpusMatching, matching) {
		t.Fatal("snapshot lost matching evidence")
	}
	if snapshot.ID == "" || snapshot.ReviewID != reviewID || snapshot.ProtocolFingerprint != protocol ||
		snapshot.ProtocolVersion != 1 || snapshot.DedupAlgorithmVersion != "nexus-corpus-resolution-v1" ||
		snapshot.RecordCount != 4 || snapshot.StudyCount != 3 || snapshot.Fingerprint == expectedFingerprint ||
		len(snapshot.Studies) != len(expectedStudies) {
		t.Fatalf("unexpected resolved snapshot: %+v, base fingerprint %s", snapshot, expectedFingerprint)
	}
	var studyIDs []string
	for index, study := range snapshot.Studies {
		if study.ID == "" || study.SnapshotID != snapshot.ID {
			t.Fatalf("study %d has wrong snapshot binding: %+v", index, study)
		}
		studyIDs = append(studyIDs, study.ID)
		study.ID, study.SnapshotID = "", ""
		if !reflect.DeepEqual(study, expectedStudies[index]) {
			t.Fatalf("accepted study differs from preview: %+v versus %+v", study, expectedStudies[index])
		}
	}
	for _, key := range []string{"accept", "accept-new-key"} {
		status, body = post(corpusBase+"/accept", key, payload)
		var replay workspace.CorpusSnapshot
		requireCorpusCompatResponse(t, http.StatusCreated, status, body, &replay)
		if !reflect.DeepEqual(replay, snapshot) {
			t.Fatalf("acceptance replay %q changed the snapshot: %+v", key, replay)
		}
	}

	status, body = post(corpusBase+"/screening-batches", "screening-batch", map[string]string{})
	var batch workspace.ScreeningBatch
	requireCorpusCompatResponse(t, http.StatusCreated, status, body, &batch)
	sortedIDs := slices.Clone(studyIDs)
	slices.Sort(sortedIDs)
	batchHash := compatSHA(mustJSON(map[string]any{
		"protocol_fingerprint": protocol, "snapshot_fingerprint": snapshot.Fingerprint, "study_ids": sortedIDs,
	}))
	if batch.ID == "" || batch.ReviewID != reviewID || batch.SnapshotID != snapshot.ID ||
		batch.ProtocolFingerprint != protocol || batch.SnapshotFingerprint != snapshot.Fingerprint || batch.BatchSHA256 != batchHash {
		t.Fatalf("screening batch lost its binding: %+v", batch)
	}

	batchPath := corpusBase + "/screening-batches/" + batch.ID
	var screen workspace.ScreeningBatch
	read(batchPath+"?seat=Researcher%20A", &screen)
	wantScreeningStudies := []workspace.ScreeningStudy{
		{ID: studyIDs[0], Title: upload.Records[0].Title, Authors: upload.Records[0].Authors, Year: upload.Records[0].Year, Abstract: doiStudy.DisplayAbstract},
		{ID: studyIDs[1], Title: upload.Records[1].Title, Authors: upload.Records[1].Authors, Year: upload.Records[1].Year, Abstract: weakStudy.DisplayAbstract},
		{ID: studyIDs[2], Title: harvest.Records[1].Title, Authors: harvest.Records[1].Authors, Year: harvest.Records[1].Year, Abstract: third.DisplayAbstract},
	}
	if len(screen.Studies) == 0 || len(screen.Studies[0].FieldSources) != 6 || screen.Studies[0].FieldSources[3].Field != "abstract" || !screen.Studies[0].FieldSources[3].Explicit || screen.Studies[0].FieldSources[3].OccurrenceRef != harvest.Records[0].OccurrenceRef {
		t.Fatalf("screening provenance: %+v", screen.Studies)
	}
	wantScreeningStudies[0].FieldSources = append([]workspace.ScreeningFieldSource{}, screen.Studies[0].FieldSources...)
	if screen.SnapshotID != snapshot.ID || screen.ProtocolFingerprint != protocol ||
		screen.SnapshotFingerprint != snapshot.Fingerprint || screen.BatchSHA256 != batchHash ||
		!reflect.DeepEqual(screen.Studies, wantScreeningStudies) {
		t.Fatalf("screening read-back changed the accepted units: %+v", screen)
	}

	votePath := batchPath + "/studies/" + studyIDs[1] + "/votes"
	vote := map[string]string{"seat": "Researcher A", "outcome": "INCLUDE", "protocol_fingerprint": protocol, "snapshot_fingerprint": snapshot.Fingerprint}
	for _, field := range []string{"protocol_fingerprint", "snapshot_fingerprint"} {
		original := vote[field]
		vote[field] = preview.PreviewDigest
		status, body := post(votePath, "wrong-"+field, vote)
		vote[field] = original
		if status != http.StatusConflict || !bytes.Contains(body, []byte("STALE_BINDING")) {
			t.Fatalf("screening accepted an incorrect %s: %d %s", field, status, body)
		}
	}
	read(batchPath+"?seat=Researcher%20A", &screen)
	if !reflect.DeepEqual(screen.Studies, wantScreeningStudies) {
		t.Fatalf("a stale vote changed the screening studies: %+v", screen.Studies)
	}
	status, body = post(votePath, "bound-vote", vote)
	var event workspace.ScreeningEvent
	requireCorpusCompatResponse(t, http.StatusCreated, status, body, &event)
	if event.ID == "" || event.BatchID != batch.ID || event.StudyID != studyIDs[1] || event.Outcome != "INCLUDE" {
		t.Fatalf("valid vote targeted an unexpected study or batch: %+v", event)
	}
	var afterVote workspace.ScreeningBatch
	read(batchPath+"?seat=Researcher%20A", &afterVote)
	if len(afterVote.Studies) != len(wantScreeningStudies) || !reflect.DeepEqual(afterVote.Studies[1].OwnHead, &event) {
		t.Fatalf("valid bound vote did not survive read-back: %+v", afterVote.Studies)
	}

	if afterVote.Studies[2].OwnHead != nil {
		t.Fatal("vote propagated to a candidate")
	}
	var persisted workspace.CorpusSnapshot
	read(corpusBase+"/snapshot", &persisted)
	if !reflect.DeepEqual(persisted, snapshot) {
		t.Fatalf("accepted snapshot changed after screening: %+v", persisted)
	}
}

func requireCorpusCompatResponse(t *testing.T, wantStatus, status int, body []byte, target any) {
	t.Helper()
	if status != wantStatus {
		t.Fatalf("HTTP status %d, expected %d: %s", status, wantStatus, body)
	}
	if err := json.Unmarshal(body, target); err != nil {
		t.Fatalf("decode response: %v: %s", err, body)
	}
}

func compatSHA(raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
func TestCorpusOccurrenceIntegrity(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	actor, err := store.LocalActor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.Create(ctx, actor, "occurrences", "Synthetic occurrences")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "occurrences")
	const ris = "TY  - JOUR\nTI  - Repeat\nAU  - Doe, J\nPY  - 2023\nAB  - First sentence.\nSecond sentence.\nER  - \n"
	stage := func(key string) (workspace.CorpusSource, error) {
		return store.StageSource(ctx, actor, ws.ID, review, key, "Repeated", "same.ris", []byte(ris))
	}
	first, err := stage("upload-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Diagnostics) != 1 || first.Diagnostics[0].Code != "IMPORT_RIS_ABSTRACT_CONTINUATION" || first.Diagnostics[0].Position != 1 || len(first.Records) != 1 || first.Records[0].Abstract == nil || *first.Records[0].Abstract != "First sentence. Second sentence." {
		t.Fatalf("recovery: %+v", first)
	}
	replay, err := stage("upload-a")
	if err != nil || !reflect.DeepEqual(first, replay) {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	second, err := stage("upload-b")
	if err != nil {
		t.Fatal(err)
	}
	if first.SHA256 != second.SHA256 || first.ID == second.ID || first.Records[0].OccurrenceRef == second.Records[0].OccurrenceRef {
		t.Fatal("repeated imports lost their identity")
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil || preview.StudyCount != 2 || len(preview.Candidates) != 1 || preview.Candidates[0].Left != first.Records[0].OccurrenceRef || preview.Candidates[0].Right != second.Records[0].OccurrenceRef {
		t.Fatalf("repeat: %+v %v", preview, err)
	}
	// Simulate an unmarked source in this disposable workspace.
	db, err := sql.Open("sqlite", filepath.Join(root, ws.ID, "workspace.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE corpus_sources SET parser_version='' WHERE id=?", first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := stage("upload-c"); !errors.Is(err, workspace.ErrCorpusParser) {
		t.Fatalf("mixed parser staging: %v", err)
	}
	if _, err := store.PreviewCorpus(ctx, actor, ws.ID, review); !errors.Is(err, workspace.ErrCorpusParser) {
		t.Fatalf("unmarked preview: %v", err)
	}
	if _, err := store.AcceptCorpus(ctx, actor, ws.ID, review, "unmarked", preview.PreviewDigest); !errors.Is(err, workspace.ErrCorpusParser) {
		t.Fatalf("unmarked acceptance: %v", err)
	}

	conflictReview, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "conflicts")
	pair := strings.Replace(ris, "AB  -", "DO  - 10.1000/a\nDO  - 10.1000/b\nAB  -", 1) + strings.Replace(ris, "AB  -", "DO  - 10.1000/a\nAB  -", 1)
	if _, err := store.StageSource(ctx, actor, ws.ID, conflictReview, "conflicts-upload", "Conflicts", "ids.ris", []byte(pair)); err != nil {
		t.Fatal(err)
	}
	conflicts, err := store.PreviewCorpus(ctx, actor, ws.ID, conflictReview)
	if err != nil || conflicts.StudyCount != 2 || len(conflicts.Candidates) != 1 || !slices.Contains(conflicts.Candidates[0].Conflicts, corpus.ConflictDOI) {
		t.Fatalf("second DOI lost: %+v %v", conflicts, err)
	}

	large, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "bounded")
	// 143 choose 2 exceeds the 10,000 suggestion limit.
	if _, err := store.StageSource(ctx, actor, ws.ID, large, "bounded-upload", "Bounded", "many.ris", []byte(strings.Repeat(ris, 143))); err != nil {
		t.Fatal(err)
	}
	bounded, err := store.PreviewCorpus(ctx, actor, ws.ID, large)
	if err != nil || bounded.StudyCount != 143 || !bounded.CandidatesTruncated || len(bounded.Candidates) != 10000 {
		t.Fatalf("groups=%d truncated=%v candidates=%d err=%v", bounded.StudyCount, bounded.CandidatesTruncated, len(bounded.Candidates), err)
	}
	if bounded.DuplicateReview == nil || !bounded.DuplicateReview.CandidateListIncomplete || len(bounded.DuplicateReview.CandidateComponents) != 1 || bounded.DuplicateReview.CandidateComponents[0].Disposition != workspace.DuplicateIndividualReview {
		t.Fatalf("truncated candidate assessment: %+v", bounded.DuplicateReview)
	}
	for i, study := range bounded.Studies {
		if study.Records[0].Position != i+1 {
			t.Fatal("lexical order changed occurrence order")
		}
	}
	frozen, err := store.AcceptCorpus(ctx, actor, ws.ID, large, "bounded-accept", bounded.PreviewDigest)
	if err != nil || frozen.StudyCount != 143 || !reflect.DeepEqual(frozen.CorpusMatching, bounded.CorpusMatching) {
		t.Fatalf("bounded acceptance: %v", err)
	}
	persisted, err := store.GetCorpusSnapshot(ctx, actor, ws.ID, large)
	if err != nil || !reflect.DeepEqual(frozen, persisted) {
		t.Fatalf("bounded snapshot readback: %v", err)
	}
}
