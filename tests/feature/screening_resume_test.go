package feature_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"app/internal/workspace"
)

func TestScreeningResume(t *testing.T) {
	ctx := context.Background()
	source, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	actor, err := source.LocalActor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := source.Create(ctx, actor, "screening-resume", "Screening resume")
	if err != nil {
		t.Fatal(err)
	}
	reviewID, _, _ := confirmedReviewForCorpus(t, source, actor, ws.ID, "resume")

	h := startResearchHTTP(t, source, actor)
	h.login(t)
	corpusBase := "/api/v1/research/workspaces/" + ws.ID + "/reviews/" + reviewID + "/corpus"
	ris := []byte("TY  - JOUR\nTI  - Synthetic screening resume study\nAU  - Example, Researcher\nPY  - 2024\nER  -\n")
	status, body := h.stageCorpus(t, corpusBase+"/sources", "resume-source", "Synthetic source", "resume.ris", ris)
	if status != http.StatusCreated {
		t.Fatalf("stage corpus: %d %s", status, body)
	}
	headers := headersFor(h, t)
	headers["Idempotency-Key"] = "resume-accept"
	headers["Content-Type"] = "application/json"
	status, body = h.request(t, http.MethodPost, corpusBase+"/accept", currentAcceptanceBody(t, h, corpusBase), headers)
	if status != http.StatusCreated {
		t.Fatalf("accept corpus: %d %s", status, body)
	}
	var snapshot workspace.CorpusSnapshot
	if err := json.Unmarshal(body, &snapshot); err != nil || snapshot.StudyCount != 1 {
		t.Fatalf("accepted snapshot: %s (%v)", body, err)
	}

	post := func(h *researchHTTP, path, key string, payload any) (int, []byte) {
		t.Helper()
		hdrs := headersFor(h, t)
		hdrs["Idempotency-Key"] = key
		hdrs["Content-Type"] = "application/json"
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return h.request(t, http.MethodPost, path, string(raw), hdrs)
	}

	status, body = post(h, corpusBase+"/screening-batches", "resume-batch-1", map[string]any{})
	if status != http.StatusCreated {
		t.Fatalf("create batch: %d %s", status, body)
	}
	var batch workspace.ScreeningBatch
	if err := json.Unmarshal(body, &batch); err != nil {
		t.Fatal(err)
	}
	status, body = h.request(t, http.MethodGet, corpusBase+"/screening-batches/"+batch.ID+"?seat=Researcher%20A", "", headersFor(h, t))
	if status != http.StatusOK {
		t.Fatalf("get batch: %d %s", status, body)
	}
	if err := json.Unmarshal(body, &batch); err != nil || len(batch.Studies) != 1 {
		t.Fatalf("batch studies: %s (%v)", body, err)
	}
	studyID := batch.Studies[0].ID
	votePath := corpusBase + "/screening-batches/" + batch.ID + "/studies/" + studyID + "/votes"
	status, body = post(h, votePath, "resume-maybe", map[string]any{"seat": "Researcher A", "outcome": "MAYBE"})
	var vote workspace.ScreeningEvent
	if err := json.Unmarshal(body, &vote); err != nil || status != http.StatusCreated || vote.Outcome != "MAYBE" {
		t.Fatalf("record MAYBE: %d %s (%v)", status, body, err)
	}

	status, body = post(h, corpusBase+"/screening-batches", "resume-batch-2", map[string]any{})
	var reopened workspace.ScreeningBatch
	if err := json.Unmarshal(body, &reopened); err != nil || status != http.StatusCreated || reopened.ID != batch.ID {
		t.Fatalf("reopen before backup: %d %s (%v)", status, body, err)
	}

	backup, err := source.Backup(ctx, actor, ws.ID)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	restoredActor, err := restored.LocalActor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	inspection, err := restored.StageRestore(ctx, restoredActor, bytes.NewReader(backup.Data), int64(len(backup.Data)))
	if err != nil {
		t.Fatal(err)
	}
	if inspection.WorkspaceID != ws.ID {
		t.Fatalf("restored workspace mismatch: %+v", inspection)
	}
	restoreStatus, err := restored.ConfirmRestore(ctx, restoredActor, inspection.RestoreID, inspection.ManifestDigest)
	if err != nil || restoreStatus.State != "published" {
		t.Fatalf("confirm restore: %+v (%v)", restoreStatus, err)
	}

	resumeHTTP := startResearchHTTP(t, restored, restoredActor)
	resumeHTTP.login(t)
	status, body = post(resumeHTTP, corpusBase+"/screening-batches", "resume-batch-after-restore", map[string]any{})
	var resumedBatch workspace.ScreeningBatch
	if err := json.Unmarshal(body, &resumedBatch); err != nil || status != http.StatusCreated || resumedBatch.ID != batch.ID {
		t.Fatalf("batch after restore: %d %s (%v)", status, body, err)
	}
	status, body = resumeHTTP.request(t, http.MethodGet, corpusBase+"/screening-batches/"+batch.ID+"?seat=Researcher%20A", "", headersFor(resumeHTTP, t))
	if status != http.StatusOK {
		t.Fatalf("get batch after restore: %d %s", status, body)
	}
	if err := json.Unmarshal(body, &resumedBatch); err != nil {
		t.Fatal(err)
	}
	resumedStudy := ""
	for _, study := range resumedBatch.Studies {
		if study.ID == studyID {
			resumedStudy = study.ID
			if study.OwnHead == nil || study.OwnHead.ID != vote.ID || study.OwnHead.Outcome != "MAYBE" {
				t.Fatalf("MAYBE vote after restore: %+v", study.OwnHead)
			}
		}
	}
	if resumedStudy == "" {
		t.Fatalf("restored batch missing study %s: %+v", studyID, resumedBatch.Studies)
	}

	status, body = post(resumeHTTP, corpusBase+"/screening-batches/"+batch.ID+"/collect", "resume-collect", map[string]any{})
	var collection workspace.ScreeningCollection
	if err := json.Unmarshal(body, &collection); err != nil || status != http.StatusCreated || len(collection.Finals) != 1 {
		t.Fatalf("collect after restore: %d %s (%v)", status, body, err)
	}
	if final := collection.Finals[0]; final.StudyID != studyID || final.Outcome != "MAYBE" || final.Source != "single" || len(final.ParentIDs) != 1 || final.ParentIDs[0] != vote.ID {
		t.Fatalf("collected final: %+v", final)
	}
}
