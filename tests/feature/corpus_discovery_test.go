package feature_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"app/internal/workspace"
	"github.com/nexus-scholar/scholar-discovery/discovery"
	"github.com/nexus-scholar/scholar-discovery/providers"
)

func TestStructuredDiscoveryCorpus(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	store, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	actor, err := store.LocalActor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.Create(ctx, actor, "structured", "Synthetic workspace")
	if err != nil {
		t.Fatal(err)
	}
	review, protocol, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "structured")

	// The third record is a same-title/year Discovery hint with a different author.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/works" {
			t.Errorf("unexpected provider lookup: %s", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","message-type":"work-list","message":{"total-results":4,"items":[
 {"title":["Weed mapping"],"author":[{"family":"Rossi"}],"issued":{"date-parts":[[2021]]},"type":"journal-article","container-title":["Field Studies"],"URL":"https://example.org/first"},
 {"title":["Weed mapping"],"author":[{"family":"Chen"}],"issued":{"date-parts":[[2023]]}},
 {"title":["Weed mapping"],"author":[{"family":"Chen"}],"issued":{"date-parts":[[2021]]}},
 {"title":["DOI group"],"author":[{"family":"Lee"}],"issued":{"date-parts":[[2024]]},"DOI":"10.1000/MAP"}
 ]}}`))
	}))
	defer server.Close()
	store.SetDiscoveryProviders(providers.New(providers.Config{Live: true, BaseURLs: map[string]string{"crossref": server.URL}}))
	run, err := store.StartDiscovery(ctx, actor, ws.ID, "harvest", workspace.DiscoveryOptions{
		Scope: workspace.DiscoveryScope{Kind: "review", ID: review}, Purpose: discovery.PurposeHarvest, Providers: []string{"crossref"},
	})
	if err != nil || run.Status != discovery.RunSucceeded || len(run.Records) != 4 {
		t.Fatalf("harvest: %+v %v", run, err)
	}
	a, b := run.Records[0], run.Records[1]
	if a.Title != b.Title || a.DOI != "" || b.DOI != "" || a.Year == nil || *a.Year != 2021 || b.Year == nil || *b.Year != 2023 || a.Authors[0] != "Rossi" || b.Authors[0] != "Chen" || a.ProviderID == b.ProviderID || !strings.HasPrefix(a.ProviderID, "synthetic:sha256:") || !strings.HasPrefix(b.ProviderID, "synthetic:sha256:") {
		t.Fatalf("identity: %+v %+v", a, b)
	}
	if !run.Records[2].Duplicate || run.Records[2].DuplicateOf == "" || a.Venue != "Field Studies" || a.Type != "journal-article" || a.URL != "https://example.org/first" || a.OpenAccess != nil {
		t.Fatalf("provider evidence: %+v", run.Records)
	}
	if _, err := store.ResolveDiscoveryIdentifier(ctx, actor, ws.ID, "crossref", discovery.Identifier{ProviderID: a.ProviderID}); !errors.As(err, new(*workspace.DiscoveryInvalid)) {
		t.Fatalf("fingerprint lookup: %v", err)
	}
	server.Close()
	stage := func(key string) workspace.CorpusSource {
		t.Helper()
		src, err := store.StageDiscoveryRun(ctx, actor, ws.ID, review, run.ID, key, "")
		if err != nil {
			t.Fatal(err)
		}
		return src
	}
	first := stage("first")
	if first.Format != "discovery" || first.DiscoveryRunID != run.ID || len(first.Records) != 4 || !reflect.DeepEqual(first, stage("first")) {
		t.Fatal("structured receipt mismatch")
	}
	for i, r := range first.Records {
		if r.Discovery == nil || r.Discovery.Ordinal != i || r.Discovery.RunID != run.ID || !reflect.DeepEqual(r.Discovery.Record, run.Records[i]) || r.Position != i+1 {
			t.Fatalf("occurrence %d: %+v", i, r)
		}
	}
	stale, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil || stale.StudyCount != 4 || len(stale.Candidates) != 0 {
		t.Fatalf("Discovery hint affected membership: %+v %v", stale, err)
	}
	if stale.DuplicateReview == nil || len(stale.DuplicateReview.Occurrences) != 4 {
		t.Fatal("missing Discovery assessment evidence")
	}
	evidence := stale.DuplicateReview.Occurrences[0]
	if evidence.Discovery == nil || evidence.Discovery.RunID != run.ID || evidence.Discovery.Ordinal != 0 || evidence.Discovery.Record.Venue != "Field Studies" || len(evidence.Record.Fields) != 0 || len(evidence.Record.PublicationTypes) != 1 {
		t.Fatalf("Discovery evidence: %+v", evidence)
	}
	second := stage("second")
	if first.ID == second.ID || first.SHA256 != second.SHA256 || first.Records[0].OccurrenceRef == second.Records[0].OccurrenceRef {
		t.Fatal("repeated import lost occurrence identity")
	}
	if _, err := store.AcceptCorpus(ctx, actor, ws.ID, review, "stale", stale.PreviewDigest); !errors.Is(err, workspace.ErrCorpusPreviewStale) {
		t.Fatalf("stale acceptance: %v", err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil || preview.RecordCount != 8 || preview.StudyCount != 7 || len(preview.Candidates) != 3 || preview.Studies[3].Rule != "doi" || len(preview.Studies[3].Records) != 2 {
		t.Fatalf("matching: %+v %v", preview, err)
	}
	preview = reviewUnsafeGroups(t, store, actor, ws.ID, review)
	snapshot, err := store.AcceptCorpus(ctx, actor, ws.ID, review, "accepted", preview.PreviewDigest)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := store.CreateScreeningBatch(ctx, actor, ws.ID, review, "screen")
	if err != nil {
		t.Fatal(err)
	}
	study := snapshot.Studies[0]
	if !strings.HasPrefix(study.ID, "STY-") || !reflect.DeepEqual(study.Records[0], first.Records[0]) {
		t.Fatalf("study identity: %+v", study)
	}
	vote := workspace.ScreeningVoteInput{Seat: "Reviewer", Outcome: "INCLUDE", ProtocolFingerprint: &protocol, SnapshotFingerprint: &snapshot.Fingerprint}
	event, err := store.CastVote(ctx, actor, ws.ID, review, batch.ID, study.ID, "vote", vote)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}

	store = reopened
	sources, err := store.ListCorpusSources(ctx, actor, ws.ID, review)
	if err != nil || !reflect.DeepEqual(sources, []workspace.CorpusSource{first, second}) {
		t.Fatalf("source provenance after reopening: %v", err)
	}
	if !reflect.DeepEqual(stage("first"), first) {
		t.Fatal("stage replay changed after acceptance")
	}
	for _, key := range []string{"accepted", "retry"} {
		replay, err := store.AcceptCorpus(ctx, actor, ws.ID, review, key, preview.PreviewDigest)
		if err != nil || !reflect.DeepEqual(snapshot, replay) {
			t.Fatalf("snapshot replay %s: %v", key, err)
		}
	}
	view, err := store.GetScreeningBatch(ctx, actor, ws.ID, review, batch.ID, "Reviewer", false)
	if err != nil || len(view.Studies) != 7 || view.BatchSHA256 != batch.BatchSHA256 || !reflect.DeepEqual(view.Studies[0].OwnHead, &event) || view.Studies[4].OwnHead != nil {
		t.Fatalf("screening after reopen: %+v %v", view, err)
	}
	if _, err := store.VerifyAudit(ctx, actor, ws.ID); err != nil {
		t.Fatal(err)
	}
	// Corrupt only the disposable staged JSON. A valid Discovery run must
	// never silently repair a changed snapshot source.
	db, err := sql.Open("sqlite", filepath.Join(root, ws.ID, "workspace.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("UPDATE corpus_sources SET original_bytes=? WHERE id=?", []byte("[]"), first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.GetCorpusSnapshot(ctx, actor, ws.ID, review); !errors.Is(err, workspace.ErrUnavailable) {
		t.Fatalf("changed source accepted: %v", err)
	}
}

func TestResolvedSnapshotPreservesDiscoveryOccurrence(t *testing.T) {
	ctx := context.Background()
	store, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	actor, err := store.LocalActor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := store.Create(ctx, actor, "resolved-discovery", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "resolved-discovery")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","message-type":"work-list","message":{"total-results":1,"items":[{"title":["Synthetic study"],"author":[{"family":"Lee"}],"issued":{"date-parts":[[2024]]},"type":"journal-article","container-title":["Field Studies"],"DOI":"10.1000/map"}]}}`))
	}))
	defer server.Close()
	store.SetDiscoveryProviders(providers.New(providers.Config{Live: true, BaseURLs: map[string]string{"crossref": server.URL}}))
	run, err := store.StartDiscovery(ctx, actor, ws.ID, "run", workspace.DiscoveryOptions{Scope: workspace.DiscoveryScope{Kind: "review", ID: review}, Purpose: discovery.PurposeHarvest, Providers: []string{"crossref"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"one", "two"} {
		if _, err = store.StageDiscoveryRun(ctx, actor, ws.ID, review, run.ID, key, ""); err != nil {
			t.Fatal(err)
		}
	}
	before, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	refs := before.DuplicateReview.Groups[0].Members
	_, err = store.RecordDuplicateDecision(ctx, actor, ws.ID, review, "separate", workspace.DuplicateDecisionInput{PreviewDigest: before.PreviewDigest, Members: refs, Action: "keep_separate", Rationale: "Reviewed separately"})
	if err != nil {
		t.Fatal(err)
	}
	after, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.AcceptCorpus(ctx, actor, ws.ID, review, "accept", after.PreviewDigest)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Studies) != 2 || snapshot.Studies[0].Records[0].Discovery == nil || snapshot.Studies[0].ResolvedFields.Venue == nil || *snapshot.Studies[0].ResolvedFields.Venue != "Field Studies" {
		t.Fatalf("discovery binding: %+v", snapshot)
	}
	readback, err := store.GetCorpusSnapshot(ctx, actor, ws.ID, review)
	if err != nil || len(readback.Studies) != 2 || readback.Studies[0].Records[0].Discovery.RunID != run.ID {
		t.Fatalf("discovery readback: %+v %v", readback, err)
	}
}
