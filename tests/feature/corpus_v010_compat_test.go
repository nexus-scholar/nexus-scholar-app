//go:build corpus_compat

package feature_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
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
	compatDedupVersion = "corpus-dedup-v2"
	compatSharedDOI    = "10.1000/compat-shared"
	compatNBIB         = "PMID- 41000001\nTI  - Uploaded DOI title\nFAU - Rossi, M.\nDP  - 2024\n" +
		"AID - 10.1000/COMPAT-SHARED [doi]\nPT  - Journal Article\n\n" +
		"PMID- 41000002\nTI  - Canopy segmentation.\nFAU - Lee, Morgan\nDP  - 2023\n" +
		"AB  - Uploaded weak-match abstract.\nPT  - Journal Article\n"
)

// tests/test-corpus-compat.ps1 supplies the published module for this build tag.
func TestResearchCorpusV010Compatibility(t *testing.T) {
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
			Year: &year, DOI: compatSharedDOI, Abstract: "Discovery DOI abstract."},
		discovery.Record{ProviderID: "weak-match", Title: "CANOPY SEGMENTATION", Authors: []string{"Lee, Avery"},
			Year: &year, Abstract: "Discovery weak-match abstract."},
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

	var preview workspace.CorpusPreview
	read(corpusBase+"/preview", &preview)
	doiStudy := workspace.CorpusStudy{
		RepresentativeRecordID: upload.Records[0].ID, DisplayAbstract: harvest.Records[0].Abstract,
		Rule: "doi", Records: []workspace.CorpusRecord{upload.Records[0], harvest.Records[0]},
	}
	weakStudy := workspace.CorpusStudy{
		RepresentativeRecordID: upload.Records[1].ID, DisplayAbstract: upload.Records[1].Abstract,
		Rule: "fuzzy_title_author_year", Records: []workspace.CorpusRecord{upload.Records[1], harvest.Records[1]},
	}
	expectedStudies := []workspace.CorpusStudy{doiStudy, weakStudy}
	expectedPreviewDigest := "sha256:" + compatSHA(mustJSON([]any{
		reviewID, protocol, compatDedupVersion, [][2]string{{upload.ID, upload.SHA256}, {harvest.ID, harvest.SHA256}}, expectedStudies,
	}))
	if preview.RecordCount != 4 || preview.StudyCount != 2 || preview.PreviewDigest != expectedPreviewDigest ||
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

	payload := map[string]string{"preview_digest": preview.PreviewDigest}
	status, body = post(corpusBase+"/accept", "accept", payload)
	var snapshot workspace.CorpusSnapshot
	requireCorpusCompatResponse(t, http.StatusCreated, status, body, &snapshot)
	expectedFingerprint := compatSnapshotFingerprint(protocol, upload.SHA256, harvest.SHA256)
	if snapshot.ID == "" || snapshot.ReviewID != reviewID || snapshot.ProtocolFingerprint != protocol ||
		snapshot.ProtocolVersion != 1 || snapshot.DedupAlgorithmVersion != compatDedupVersion ||
		snapshot.RecordCount != 4 || snapshot.StudyCount != 2 || snapshot.Fingerprint != expectedFingerprint ||
		len(snapshot.Studies) != len(expectedStudies) {
		t.Fatalf("unexpected accepted snapshot: %+v, expected fingerprint %s", snapshot, expectedFingerprint)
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
		"protocol_fingerprint": protocol, "snapshot_fingerprint": expectedFingerprint, "study_ids": sortedIDs,
	}))
	if batch.ID == "" || batch.ReviewID != reviewID || batch.SnapshotID != snapshot.ID ||
		batch.ProtocolFingerprint != protocol || batch.SnapshotFingerprint != expectedFingerprint || batch.BatchSHA256 != batchHash {
		t.Fatalf("screening batch lost its binding: %+v", batch)
	}

	batchPath := corpusBase + "/screening-batches/" + batch.ID
	var screen workspace.ScreeningBatch
	read(batchPath+"?seat=Researcher%20A", &screen)
	wantScreeningStudies := []workspace.ScreeningStudy{
		{ID: studyIDs[0], Title: upload.Records[0].Title, Authors: upload.Records[0].Authors, Year: upload.Records[0].Year, Abstract: doiStudy.DisplayAbstract},
		{ID: studyIDs[1], Title: upload.Records[1].Title, Authors: upload.Records[1].Authors, Year: upload.Records[1].Year, Abstract: weakStudy.DisplayAbstract},
	}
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

	compareCorpusV010(t, root, ws.ID, upload, harvest)
	var persisted workspace.CorpusSnapshot
	read(corpusBase+"/snapshot", &persisted)
	if !reflect.DeepEqual(persisted, snapshot) {
		t.Fatalf("accepted snapshot changed after screening and comparison: %+v", persisted)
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

func compatSnapshotFingerprint(protocol, uploadSHA, harvestSHA string) string {
	doi := []string{
		compatSHA([]byte(uploadSHA + "|1|uploaded doi title|2024|" + compatSharedDOI + "|rossi")),
		compatSHA([]byte(harvestSHA + "|1|discovery doi title|2024|" + compatSharedDOI + "|rossi")),
	}
	weak := []string{
		compatSHA([]byte(uploadSHA + "|2|canopy segmentation|2023||lee")),
		compatSHA([]byte(harvestSHA + "|2|canopy segmentation|2024||lee")),
	}
	slices.Sort(doi)
	slices.Sort(weak)
	studies := [][]string{doi, weak}
	if doi[0] > weak[0] {
		studies[0], studies[1] = studies[1], studies[0]
	}
	records := slices.Concat(doi, weak)
	slices.Sort(records)
	wire := struct {
		Protocol string     "json:\"protocol_fingerprint\""
		Version  string     "json:\"dedup_algorithm_version\""
		Records  []string   "json:\"record_hashes\""
		Studies  [][]string "json:\"studies\""
	}{protocol, compatDedupVersion, records, studies}
	return "sha256:" + compatSHA(mustJSON(wire))
}

func compatSHA(raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func compareCorpusV010(t *testing.T, root, workspaceID string, upload, harvest workspace.CorpusSource) {
	t.Helper()
	path := filepath.ToSlash(filepath.Join(root, workspaceID, "workspace.sqlite"))
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var records []corpus.MatchRecord
	for _, source := range []workspace.CorpusSource{upload, harvest} {
		var raw []byte
		if err := db.QueryRow("SELECT original_bytes FROM corpus_sources WHERE id = ?", source.ID).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if compatSHA(raw) != source.SHA256 || int64(len(raw)) != source.ByteSize ||
			(source.ID == upload.ID && !bytes.Equal(raw, []byte(compatNBIB))) {
			t.Fatalf("staged bytes do not match the source receipt: %s", source.Label)
		}
		parsed, err := corpus.Parse(source.FileName, raw)
		if err != nil || parsed.SourceDigest != "sha256:"+source.SHA256 ||
			len(parsed.Records) != len(source.Records) || len(parsed.Diagnostics) != 0 {
			t.Fatalf("v0.1.0 parsing disagrees on source %s: %+v, %v", source.Label, parsed, err)
		}
		for index, record := range parsed.Records {
			staged := source.Records[index]
			if record.Position != staged.Position || staged.Title == nil || record.Title != *staged.Title ||
				!slices.Equal(record.Authors, staged.Authors) || !reflect.DeepEqual(record.Year, staged.Year) {
				t.Fatalf("v0.1.0 metadata disagrees with staged record: %+v vs %+v", record, staged)
			}
			key, err := corpus.SourceRecordKey(parsed.SourceDigest, record.Position)
			if err != nil {
				t.Fatal(err)
			}
			ref := fmt.Sprintf("%02d/%s", source.StagingSeq, key)
			records = append(records, corpus.MatchRecord{Ref: ref, Record: record})
		}
	}

	match, err := corpus.Match(records, corpus.MatchOptions{})
	if err != nil || match.Profile != "corpus-match-v1" || match.CandidatesTruncated ||
		len(match.Groups) != 3 || len(match.Candidates) != 1 {
		t.Fatalf("unexpected v0.1.0 result: %+v, %v", match, err)
	}
	wantGroups := []corpus.Group{
		{Members: []string{records[0].Ref, records[2].Ref}, Representative: records[0].Ref, Rule: corpus.RuleDOI,
			DOI: compatSharedDOI, DisplayAbstract: "Discovery DOI abstract.", AbstractFrom: records[2].Ref},
		{Members: []string{records[1].Ref}, Representative: records[1].Ref, Rule: corpus.RuleSingleton,
			DisplayAbstract: "Uploaded weak-match abstract.", AbstractFrom: records[1].Ref},
		{Members: []string{records[3].Ref}, Representative: records[3].Ref, Rule: corpus.RuleSingleton,
			DisplayAbstract: "Discovery weak-match abstract.", AbstractFrom: records[3].Ref},
	}
	wantCandidate := corpus.Candidate{Left: records[1].Ref, Right: records[3].Ref,
		Evidence: []corpus.Evidence{{Rule: corpus.RuleTitleAuthorYear, Title: "canopy segmentation", FirstAuthor: "lee", YearDelta: 1}}}
	if !reflect.DeepEqual(match.Groups, wantGroups) || !reflect.DeepEqual(match.Candidates[0], wantCandidate) {
		t.Fatalf("v0.1.0 changed the expected groups or evidence: groups=%+v candidates=%+v", match.Groups, match.Candidates)
	}

	t.Log("4 staged records: Nexus accepted and screened 2 studies (DOI pair, title/author/year pair)")
	t.Log("the same staged bytes with Scholar Corpus v0.1.0: 3 groups (same DOI pair, two singletons) and 1 title/author/year candidate")
}
