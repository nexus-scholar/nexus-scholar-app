package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nexus-scholar/scholar-discovery/discovery"
	"github.com/nexus-scholar/scholar-discovery/providers"
)

func discoveryRegistry(records ...discovery.Record) *discovery.Registry {
	openalex := discovery.NewFake(records...)
	openalex.Key = "openalex"
	openalex.Label = "OpenAlex"
	crossref := discovery.NewFake()
	crossref.Key = "crossref"
	crossref.Label = "Crossref"
	return discovery.NewRegistry(openalex, crossref)
}

func TestDiscoveryPlanDerivesFromDraftAndReview(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(discoveryRegistry())

	draftPlan, err := s.PlanDiscovery(ctx, actor, w.ID, DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !draftPlan.Derived || draftPlan.ScopeDigest != d.Digest {
		t.Fatalf("draft plan is not bound to the draft digest: %+v", draftPlan)
	}
	want := `("weed segmentation" OR "weed mapping" OR "crop row segmentation") AND (UAV OR drone OR "uncrewed aerial vehicle") AND multispectral`
	if draftPlan.Plan.QueryText != want {
		t.Fatalf("query text = %q, want %q", draftPlan.Plan.QueryText, want)
	}
	if len(draftPlan.Plan.Legs) != 2 || draftPlan.Plan.Legs[0].Provider != "openalex" || draftPlan.Plan.Legs[1].Provider != "crossref" {
		t.Fatalf("protocol databases were not used: %+v", draftPlan.Plan.Legs)
	}
	query := draftPlan.Plan.Query
	if query.FromYear == nil || *query.FromYear != 2015 || query.ToYear == nil || *query.ToYear != 2026 {
		t.Fatalf("date range not derived: %+v", query)
	}
	if query.OpenAccess || len(query.Languages) != 0 {
		t.Fatalf("access or language scope was applied without an explicit request: %+v", query)
	}

	preview, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", preview.ID, preview.Fingerprint, preview.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	reviewPlan, err := s.PlanDiscovery(ctx, actor, w.ID, DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "review", ID: receipt.ReviewID}, Purpose: discovery.PurposeHarvest,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reviewPlan.ScopeDigest != receipt.Fingerprint || !reviewPlan.Derived {
		t.Fatalf("review plan is not bound to the protocol fingerprint: %+v", reviewPlan)
	}
	if reviewPlan.Plan.QueryText != want {
		t.Fatalf("review query text = %q", reviewPlan.Plan.QueryText)
	}
}

func TestDiscoveryDraftScopeRefusesHarvest(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(discoveryRegistry())
	_, err := s.PlanDiscovery(ctx, actor, w.ID, DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeHarvest,
	})
	var invalid *DiscoveryInvalid
	if !errors.As(err, &invalid) || invalid.Field != "purpose" {
		t.Fatalf("expected a purpose refusal, got %v", err)
	}
}

func TestDiscoveryRunPersistsLegsRecordsAndAudit(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	year := 2022
	s.SetDiscoveryProviders(discoveryRegistry(
		discovery.Record{ProviderID: "W1", Title: "Weed segmentation", DOI: "10.1/one", Year: &year},
	))
	options := DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory, Limit: 5, PageSize: 2,
	}
	run, err := s.StartDiscovery(ctx, actor, w.ID, "run-1", options)
	if err != nil {
		t.Fatal(err)
	}
	if run.ID == "" || run.Status != discovery.RunSucceeded {
		t.Fatalf("unexpected run: %+v", run)
	}
	if run.RecordCount != 1 || len(run.Records) != 1 || run.Records[0].Provider != "openalex" || run.Records[0].DOI != "10.1/one" {
		t.Fatalf("records not persisted: %+v", run.Records)
	}
	if len(run.Legs) != 2 || run.Legs[0].Status != discovery.LegComplete || run.Legs[1].Fetched != 0 {
		t.Fatalf("legs not persisted: %+v", run.Legs)
	}
	if _, err := s.VerifyAudit(ctx, actor, w.ID); err != nil {
		t.Fatalf("discovery run broke the audit chain: %v", err)
	}
	history, err := s.AuditHistory(ctx, actor, w.ID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range history.Events {
		if event.Parsed != nil && event.Parsed["action"] == "discovery_run" && event.Parsed["object_id"] == run.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("discovery run was not audited: %+v", history.Events)
	}

	replayed, err := s.StartDiscovery(ctx, actor, w.ID, "run-1", options)
	if err != nil {
		t.Fatal(err)
	}
	if replayed.ID != run.ID || replayed.RecordCount != run.RecordCount {
		t.Fatalf("replay returned a different run: %+v", replayed)
	}
	conflicting := options
	conflicting.Limit = 6
	if _, err := s.StartDiscovery(ctx, actor, w.ID, "run-1", conflicting); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed payload was not refused: %v", err)
	}

	runs, err := s.ListDiscoveryRuns(ctx, actor, w.ID, d.ID)
	if err != nil || len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("list = %+v %v", runs, err)
	}
}

func TestScholarDiscoveryRegistryAndProtocolHarvest(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(providers.New(providers.Config{}))
	descriptors, err := s.ListDiscoveryProviders(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"openalex": true, "crossref": true, "semanticscholar": true, "arxiv": true, "pubmed": true, "biorxiv": true}
	for _, provider := range descriptors {
		if !want[provider.Key] || provider.Available {
			t.Fatalf("unexpected offline provider: %+v", provider)
		}
		delete(want, provider.Key)
	}
	if len(want) != 0 {
		t.Fatalf("missing providers: %v", want)
	}

	preview, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "confirm", preview.ID, preview.Fingerprint, preview.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/works" || !strings.Contains(r.URL.Query().Get("filter"), "weed segmentation") {
			t.Errorf("expected the approved search in the OpenAlex request, got %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"meta":{"count":1},"results":[{"id":"https://openalex.org/W123","title":"Synthetic study","doi":"https://doi.org/10.1000/ABC"}]}`))
	}))
	defer server.Close()
	s.SetDiscoveryProviders(providers.New(providers.Config{
		Live: true, BaseURLs: map[string]string{"openalex": server.URL},
	}))
	options := DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "review", ID: receipt.ReviewID}, Purpose: discovery.PurposeHarvest,
		Providers: []string{"openalex"},
	}
	plan, err := s.PlanDiscovery(ctx, actor, w.ID, options)
	if err != nil || hits.Load() != 0 || plan.ScopeDigest != receipt.Fingerprint {
		t.Fatalf("preview must be offline and bound to approval: %v, hits=%d", err, hits.Load())
	}
	run, err := s.StartDiscovery(ctx, actor, w.ID, "harvest", options)
	if err != nil || hits.Load() != 1 || run.Status != discovery.RunSucceeded || len(run.Records) != 1 ||
		run.Records[0].DOI != "10.1000/abc" || run.Records[0].OpenAccess != nil || run.Plan.Digest != plan.Plan.Digest {
		t.Fatalf("unexpected stored harvest: %+v, %v", run, err)
	}
}

func TestDiscoveryPreservesLibraryPlanAndAccessEvidence(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(discoveryRegistry(
		discovery.Record{ProviderID: "A", Title: "Unknown access", Metadata: map[string]map[string]string{"openalex": {"source": "journal"}}},
		discovery.Record{ProviderID: "B", Title: "Closed access", OpenAccess: new(false)},
		discovery.Record{ProviderID: "C", Title: "Open access", OpenAccess: new(true)},
	))
	options := DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
		Providers: []string{"openalex"}, Limit: 3, PageSize: 2,
	}
	preview, err := s.PlanDiscovery(ctx, actor, w.ID, options)
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.StartDiscovery(ctx, actor, w.ID, "access-evidence", options)
	if err != nil {
		t.Fatal(err)
	}
	if run.Plan.SchemaVersion != 1 || run.Plan.Digest != preview.Plan.Digest || run.Plan.ComputedDigest() != run.Plan.Digest {
		t.Fatal("persisted plan no longer matches the versioned preview")
	}
	records, total, err := s.ListDiscoveryRunRecords(ctx, actor, w.ID, run.ID, 0, 3)
	if err != nil || total != 3 || len(records) != 3 {
		t.Fatalf("read records: total=%d, count=%d, error=%v", total, len(records), err)
	}
	if records[0].OpenAccess != nil || records[1].OpenAccess == nil || *records[1].OpenAccess ||
		records[2].OpenAccess == nil || !*records[2].OpenAccess || records[0].Metadata["openalex"]["source"] != "journal" {
		t.Fatalf("access status or provenance lost: %+v", records)
	}
}

func TestDiscoveryRunRefusesEmptyPlanAndAllowsMixedPlan(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	openalex := discovery.NewFake()
	openalex.Key = "openalex"
	openalex.Label = "OpenAlex"
	openalex.Available = false
	openalex.Disabled = "credentials unavailable"
	crossref := discovery.NewFake(discovery.Record{ProviderID: "C1", Title: "Runnable result"})
	crossref.Key = "crossref"
	crossref.Label = "Crossref"
	s.SetDiscoveryProviders(discovery.NewRegistry(openalex, crossref))
	options := DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
		Providers: []string{"openalex"},
	}

	_, err := s.StartDiscovery(ctx, actor, w.ID, "empty-plan", options)
	var invalid *DiscoveryInvalid
	if !errors.As(err, &invalid) || invalid.Field != "providers" {
		t.Fatalf("empty plan should be rejected at the server boundary, got %v", err)
	}
	runs, err := s.ListDiscoveryRuns(ctx, actor, w.ID, d.ID)
	if err != nil || len(runs) != 0 {
		t.Fatalf("empty plan persisted a run: %+v, %v", runs, err)
	}

	options.Providers = []string{"openalex", "crossref"}
	run, err := s.StartDiscovery(ctx, actor, w.ID, "mixed-plan", options)
	if err != nil {
		t.Fatalf("mixed plan should retain its runnable leg: %v", err)
	}
	if run.Status != discovery.RunPartial || len(run.Legs) != 2 || run.Legs[0].Status != discovery.LegSkipped || run.Legs[1].Status != discovery.LegComplete {
		t.Fatalf("unexpected mixed-plan result: %+v", run)
	}
	crossref.Available = false
	replay, err := s.StartDiscovery(ctx, actor, w.ID, "mixed-plan", options)
	if err != nil || replay.ID != run.ID || !replay.Replayed {
		t.Fatalf("provider outage prevented replay of a saved run: %+v, %v", replay, err)
	}
}

func TestDiscoveryRunBindsIdempotencyToScopeDigest(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(discoveryRegistry())
	options := DiscoveryOptions{Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory}
	if _, err := s.StartDiscovery(ctx, actor, w.ID, "run-digest", options); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDraft(ctx, actor, w.ID, d.ID, "edit", d.Revision, d.TemplateID, d.TemplateVersion, discoveryEditedSnapshot(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartDiscovery(ctx, actor, w.ID, "run-digest", options); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed scope digest was not refused: %v", err)
	}
}

func TestDiscoveryRunRejectsTamperedPlanAndReportsActiveRun(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(discoveryRegistry())
	if _, err := s.StartDiscovery(ctx, actor, w.ID, "run-tamper", DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
	}); err != nil {
		t.Fatal(err)
	}
	runs, err := s.ListDiscoveryRuns(ctx, actor, w.ID, "")
	if err != nil || len(runs) != 1 {
		t.Fatalf("list: %+v %v", runs, err)
	}
	db, err := s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE discovery_runs SET plan='{"purpose":"harvest"}' WHERE id=?`, runs[0].ID); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	if _, err := s.GetDiscoveryRun(ctx, actor, w.ID, runs[0].ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("tampered plan was trusted: %v", err)
	}

	options := DiscoveryOptions{Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory}
	active, err := s.StartDiscovery(ctx, actor, w.ID, "run-active", options)
	if err != nil {
		t.Fatal(err)
	}
	db, err = s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE discovery_runs SET status='running' WHERE id=?`, active.ID); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	s.markDiscoveryRunActive(active.ID, true)
	if _, err := s.StartDiscovery(ctx, actor, w.ID, "run-active", options); !errors.Is(err, ErrDiscoveryRunActive) {
		t.Fatalf("active run replay was not refused: %v", err)
	}
	s.markDiscoveryRunActive(active.ID, false)
}

func TestDiscoveryRunReportsInterruptedStatus(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(discoveryRegistry())
	run, err := s.StartDiscovery(ctx, actor, w.ID, "run-interrupted", DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
	})
	if err != nil {
		t.Fatal(err)
	}
	db, err := s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, `UPDATE discovery_runs SET status='running' WHERE id=?`, run.ID); err != nil {
		t.Fatal(err)
	}
	read, err := s.GetDiscoveryRun(ctx, actor, w.ID, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if read.Status != RunInterrupted {
		t.Fatalf("status = %q, want interrupted", read.Status)
	}
}

func TestDiscoveryRequiresWorkspaceOwnership(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(discoveryRegistry())
	if _, err := s.PlanDiscovery(ctx, "another-owner", w.ID, DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-actor plan was not refused: %v", err)
	}
	if _, err := s.StartDiscovery(ctx, "another-owner", w.ID, "run", DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-actor run was not refused: %v", err)
	}
	if _, err := s.GetDiscoveryRun(ctx, actor, "WSP-00000000000000000000000000000000", "DRN-x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown workspace was not refused: %v", err)
	}
}

func TestDiscoveryRejectsInvalidOptions(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(discoveryRegistry())
	for name, options := range map[string]DiscoveryOptions{
		"missing scope":      {Purpose: discovery.PurposeExploratory},
		"unknown purpose":    {Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: "browse"},
		"unknown scope kind": {Scope: DiscoveryScope{Kind: "protocol", ID: d.ID}, Purpose: discovery.PurposeExploratory},
	} {
		if _, err := s.PlanDiscovery(ctx, actor, w.ID, options); err == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
}

func TestDiscoveryPlanSkipsUnconfiguredProtocolDatabases(t *testing.T) {
	ctx, s, actor, w, _ := acceptanceProtocolFixture(t)
	s.SetDiscoveryProviders(discoveryRegistry())
	snapshot := discoverySnapshotWith(t, func(intent map[string]json.RawMessage) {
		intent["target_databases"] = json.RawMessage(`["openalex","semanticscholar"]`)
	})
	draft, err := s.CreateDraft(ctx, actor, w.ID, "db-draft", "PRISMA_SLR", "1", snapshot)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := s.PlanDiscovery(ctx, actor, w.ID, DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: draft.ID}, Purpose: discovery.PurposeExploratory,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Plan.Legs) != 1 || plan.Plan.Legs[0].Provider != "openalex" {
		t.Fatalf("unconfigured database was not filtered: %+v", plan.Plan.Legs)
	}
	joined := strings.Join(plan.Warnings, "\n")
	if !strings.Contains(joined, "semanticscholar") {
		t.Fatalf("missing disclosure for the unsearched database: %+v", plan.Warnings)
	}
}

func TestDiscoveryPersistsCancelledRun(t *testing.T) {
	ctx := context.Background()
	_, s, actor, w, d := acceptanceProtocolFixture(t)
	blocking := &blockingDiscoveryProvider{started: make(chan struct{})}
	crossref := discovery.NewFake()
	crossref.Key = "crossref"
	s.SetDiscoveryProviders(discovery.NewRegistry(blocking, crossref))

	runCtx, cancel := context.WithCancel(ctx)
	finished := make(chan DiscoveryRun, 1)
	failures := make(chan error, 1)
	go func() {
		run, err := s.StartDiscovery(runCtx, actor, w.ID, "run-cancel", DiscoveryOptions{
			Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
		})
		if err != nil {
			failures <- err
			return
		}
		finished <- run
	}()
	<-blocking.started
	cancel()
	select {
	case err := <-failures:
		t.Fatalf("cancelled run returned an error: %v", err)
	case run := <-finished:
		if run.Status != discovery.RunCancelled || run.Legs[0].Status != discovery.LegCancelled {
			t.Fatalf("cancellation not persisted: %+v", run)
		}
		replayed, err := s.StartDiscovery(ctx, actor, w.ID, "run-cancel", DiscoveryOptions{
			Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
		})
		if err != nil || replayed.ID != run.ID || !replayed.Replayed {
			t.Fatalf("cancelled run replay: %+v %v", replayed, err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled run did not finish")
	}
	if _, err := s.VerifyAudit(ctx, actor, w.ID); err != nil {
		t.Fatalf("cancelled run broke the audit chain: %v", err)
	}
}

func TestDiscoveryRunRejectsTamperedRecords(t *testing.T) {
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	year := 2022
	s.SetDiscoveryProviders(discoveryRegistry(discovery.Record{ProviderID: "W1", Title: "Original", Year: &year}))
	run, err := s.StartDiscovery(ctx, actor, w.ID, "run-record-tamper", DiscoveryOptions{
		Scope: DiscoveryScope{Kind: "draft", ID: d.ID}, Purpose: discovery.PurposeExploratory,
	})
	if err != nil || run.RecordCount != 1 {
		t.Fatalf("run: %+v %v", run, err)
	}
	db, err := s.draftDB(ctx, actor, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE discovery_records SET record='{"provider_id":"W1","title":"Tampered"}' WHERE run_id=?`, run.ID); err != nil {
		db.Close()
		t.Fatal(err)
	}
	db.Close()
	if _, err := s.GetDiscoveryRun(ctx, actor, w.ID, run.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("tampered record was trusted: %v", err)
	}
}

type blockingDiscoveryProvider struct{ started chan struct{} }

func (p *blockingDiscoveryProvider) Describe() discovery.Descriptor {
	return discovery.Descriptor{
		Key: "openalex", Label: "OpenAlex", Version: "test-v1", Available: true,
		Purposes:   []string{discovery.PurposeHarvest, discovery.PurposeExploratory, discovery.PurposeRecall},
		Credential: "not_required",
		Capabilities: discovery.Capabilities{
			MaxPageSize: discovery.MaxPageSize, MaxRecords: discovery.GlobalCeiling,
		},
	}
}

func (p *blockingDiscoveryProvider) Translate(query discovery.Query) (discovery.TranslatedQuery, error) {
	return discovery.TranslatedQuery{Provider: "openalex", Query: query.Boolean()}, nil
}

func (p *blockingDiscoveryProvider) Fetch(ctx context.Context, _ discovery.TranslatedQuery, _ discovery.Cursor, _ int) (discovery.Batch, error) {
	select {
	case <-p.started:
	default:
		close(p.started)
	}
	<-ctx.Done()
	return discovery.Batch{}, ctx.Err()
}

func discoverySnapshotWith(t *testing.T, edit func(map[string]json.RawMessage)) json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "inception", "testdata", "native-unrestricted.intent.json"))
	if err != nil {
		t.Fatal(err)
	}
	var intent map[string]json.RawMessage
	if err := json.Unmarshal(raw, &intent); err != nil {
		t.Fatal(err)
	}
	delete(intent, "protocol_id")
	delete(intent, "genesis_timestamp")
	edit(intent)
	snapshot, err := json.Marshal(map[string]any{"intent": intent, "field_origins": map[string]string{"language_scope": "researcher"}})
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func discoveryEditedSnapshot(t *testing.T) json.RawMessage {
	t.Helper()
	return discoverySnapshotWith(t, func(intent map[string]json.RawMessage) {
		intent["title"] = json.RawMessage(`"An edited UAV review"`)
	})
}
