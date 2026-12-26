package feature_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/internal/workspace"
)

// NS-005: an acceptance click in one tab must not silently include sources
// staged in another tab after the first tab rendered its preview.
func TestRegressionCorpusStalePreviewRefusesAcceptance(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "stale-preview-ws", "Stale preview")
	if err != nil {
		t.Fatal(err)
	}
	reviewID, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "stale-preview")

	fixture := loadPhase3Fixture(t)
	var initialRIS string
	for _, source := range fixture.Sources {
		if source.Key == "ieee" && source.Format == "ris" {
			initialRIS = source.Content
		}
	}
	if initialRIS == "" {
		t.Fatal("missing IEEE RIS source in fixture")
	}
	bContent := "TY  - JOUR\nTI  - Staged later from another tab\nAU  - Researcher, B\nPY  - 2023\nER  -\n"

	h := startResearchHTTP(t, store, actor)

	h.login(t)
	base := "/api/v1/research/workspaces/" + ws.ID + "/reviews/" + reviewID + "/corpus"

	if status, body := h.stageCorpus(t, base+"/sources", "tab-a-stage", "IEEE", "ieee.ris", []byte(initialRIS)); status != http.StatusCreated {
		t.Fatalf("tab A stage: %d %s", status, body)
	}
	status, body := h.request(t, "GET", base+"/preview", "", headersFor(h, t))
	if status != http.StatusOK {
		t.Fatalf("tab A preview: %d %s", status, body)
	}
	var preview workspace.CorpusPreview
	if err := json.Unmarshal(body, &preview); err != nil {
		t.Fatal(err)
	}
	if preview.RecordCount != 4 {
		t.Fatalf("tab A preview expected 4 records, got %d", preview.RecordCount)
	}

	// Reject a missing binding even if nothing has changed yet.
	headers := headersFor(h, t)
	headers["Content-Type"] = "application/json"
	headers["Idempotency-Key"] = "tab-a-accept"
	refuse := func(payload string, want int, code string) {
		t.Helper()
		status, body := h.request(t, "POST", base+"/accept", payload, headers)
		if status != want || !strings.Contains(string(body), code) {
			t.Fatalf("accept: %d %s, want %d %s", status, body, want, code)
		}
		if status, body := h.request(t, "GET", base+"/snapshot", "", headersFor(h, t)); status != http.StatusNotFound || !strings.Contains(string(body), "CORPUS_NOT_ACCEPTED") {
			t.Fatalf("refusal left a snapshot: %d %s", status, body)
		}
	}
	refuse("{}", http.StatusUnprocessableEntity, "preview_digest")
	stale := acceptanceBody(t, preview)
	// A different four-record preview cannot authorize this review, even when
	// both totals agree. Check that conflicting DOIs stay separate on disk.
	otherID, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "other-corpus")
	other := "/api/v1/research/workspaces/" + ws.ID + "/reviews/" + otherID + "/corpus"
	var ris strings.Builder
	for _, doi := range []string{"alpha", "beta", "gamma", "delta"} {
		ris.WriteString("TY  - JOUR\nTI  - Shared title\nAU  - Rossi, M.\nPY  - 2024\nDO  - 10.1000/" + doi + "\nER  -\n")
	}
	if status, body := h.stageCorpus(t, other+"/sources", "other-stage", "Shared titles", "shared.ris", []byte(ris.String())); status != http.StatusCreated {
		t.Fatalf("stage shared titles: %d %s", status, body)
	}
	otherBody := currentAcceptanceBody(t, h, other)
	refuse(otherBody, http.StatusConflict, "CORPUS_PREVIEW_STALE")
	headers["Idempotency-Key"] = "other-accept"
	if status, body := h.request(t, "POST", other+"/accept", otherBody, headers); status != http.StatusCreated {
		t.Fatalf("accept shared titles: %d %s", status, body)
	}
	status, body = h.request(t, "GET", other+"/snapshot", "", headersFor(h, t))
	var otherSnapshot workspace.CorpusSnapshot
	if status != http.StatusOK || json.Unmarshal(body, &otherSnapshot) != nil || otherSnapshot.RecordCount != 4 || len(otherSnapshot.Studies) != 4 {
		t.Fatalf("expected four separate studies: %d %s", status, body)
	}
	headers["Idempotency-Key"] = "tab-a-accept"
	// Even a diagnostic-only source changes what the researcher is freezing.
	status, body = h.stageCorpus(t, base+"/sources", "diagnostics", "Rejected lines", "bad.ris", []byte("Malformed input\n"))
	var rejected workspace.CorpusSource
	if status != http.StatusCreated || json.Unmarshal(body, &rejected) != nil || rejected.RecordCount != 0 || len(rejected.Diagnostics) == 0 {
		t.Fatalf("expected a diagnostics-only source: %d %s", status, body)
	}
	refuse(stale, http.StatusConflict, "CORPUS_PREVIEW_STALE")
	stale = currentAcceptanceBody(t, h, base)
	// A second action stages another source before A accepts the old preview.
	if status, body := h.stageCorpus(t, base+"/sources", "tab-b-stage", "Later source", "later.ris", []byte(bContent)); status != http.StatusCreated {
		t.Fatalf("tab B stage: %d %s", status, body)
	}
	refuse(stale, http.StatusConflict, "CORPUS_PREVIEW_STALE")
	fresh := currentAcceptanceBody(t, h, base)
	status, body = h.request(t, "POST", base+"/accept", fresh, headers)
	var snapshot workspace.CorpusSnapshot
	if status != http.StatusCreated || json.Unmarshal(body, &snapshot) != nil || snapshot.RecordCount != 5 {
		t.Fatalf("accept refreshed preview: %d %s", status, body)
	}
	if status, body := h.request(t, "POST", base+"/accept", stale, headers); status != http.StatusConflict || !strings.Contains(string(body), "IDEMPOTENCY_KEY_REUSED") {
		t.Fatalf("changed retry: %d %s", status, body)
	}
}
