package feature_test

import (
	"app/internal/workspace"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestCorpusPreviewAssessesFullProposedGroups(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "assessment", "Synthetic assessment")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "assessment")
	source := "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/x\nER  -\n" +
		"TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2025\nJO  - Journal\nDO  - 10.1000/x\nER  -\n"
	staged, err := store.StageSource(ctx, actor, ws.ID, review, "stage", "Synthetic", "test.ris", []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	if preview.StudyCount != 1 || preview.DuplicateReview == nil || len(preview.DuplicateReview.Groups) != 1 {
		t.Fatalf("preview: %+v", preview)
	}
	group := preview.DuplicateReview.Groups[0]
	if group.Disposition != workspace.DuplicateIndividualReview || group.Reason != "publication years differ across records" || len(group.Members) != 2 {
		t.Fatalf("group: %+v", group)
	}
	if preview.DuplicateReview.Occurrences[0].SourceID != staged.ID || len(preview.DuplicateReview.Occurrences[0].Record.Fields) == 0 {
		t.Fatalf("evidence missing: %+v", preview.DuplicateReview)
	}
}
func TestCorpusPreviewAssessesConnectedCandidateBridge(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "bridge", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "bridge")
	record := func(doi string) string {
		return "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\n" + doi + "ER  -\n"
	}
	data := record("DO  - 10.1000/a\n") + record("") + record("DO  - 10.1000/b\n")
	src, err := store.StageSource(ctx, actor, ws.ID, review, "stage", "bridge", "bridge.ris", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	if preview.StudyCount != 3 || preview.DuplicateReview == nil || len(preview.DuplicateReview.CandidateComponents) != 1 {
		t.Fatalf("preview %+v", preview)
	}
	component := preview.DuplicateReview.CandidateComponents[0]
	if len(component.IdentifierConflicts) != 1 || component.IdentifierConflicts[0].Kind != "doi" || len(component.IdentifierConflicts[0].Values) != 2 {
		t.Fatalf("identifier conflict evidence: %+v", component.IdentifierConflicts)
	}
	if len(component.Members) != 3 || component.Disposition != workspace.DuplicateIndividualReview || component.Reason == "" {
		t.Fatalf("bridge %+v", component)
	}
	if len(preview.DuplicateReview.Occurrences) != 3 || preview.DuplicateReview.Occurrences[0].Ref != src.Records[0].OccurrenceRef {
		t.Fatal("occurrence provenance missing")
	}
	accepted, err := store.AcceptCorpus(ctx, actor, ws.ID, review, "accept", preview.PreviewDigest)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := store.AcceptCorpus(ctx, actor, ws.ID, review, "replay", preview.PreviewDigest)
	if err != nil || replay.ID != accepted.ID || replay.Fingerprint != accepted.Fingerprint {
		t.Fatalf("acceptance replay %v", err)
	}
}

func TestCorpusPreviewDiagnosticsAndNBIBAuthors(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "nbib", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "nbib")
	data := "PMID- 123\nTI  - Study\nFAU - Lee, Alice\nAU  - Lee A\nDP  - 2024\nJT  - Journal\nPT  - Journal Article\nAID - 10.1000/a [doi]\n\n"
	_, err = store.StageSource(ctx, actor, ws.ID, review, "first", "NBIB", "test.nbib", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	_, err = store.StageSource(ctx, actor, ws.ID, review, "second", "NBIB", "test.nbib", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.DuplicateReview.Groups) != 1 || preview.DuplicateReview.Groups[0].Disposition != workspace.DuplicateIndividualReview {
		t.Fatalf("AU/FAU should fall back: %+v", preview.DuplicateReview)
	}
	if preview.DuplicateReview.Groups[0].Reason != "compatible initials; identity remains ambiguous" {
		t.Fatalf("reason: %+v", preview.DuplicateReview.Groups[0])
	}
}
func TestCorpusPreviewDowngradesGroupConnectedToConflict(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "group-bridge", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "group-bridge")
	record := func(doi string) string {
		return "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\n" + doi + "ER  -\n"
	}
	data := record("DO  - 10.1000/a\n") + record("DO  - 10.1000/a\n") + record("") + record("DO  - 10.1000/b\n")
	_, err = store.StageSource(ctx, actor, ws.ID, review, "stage", "bridge", "bridge.ris", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.DuplicateReview.Groups) != 1 || preview.DuplicateReview.Groups[0].Disposition != workspace.DuplicateIndividualReview {
		t.Fatalf("proposed group escaped conflict: %+v", preview.DuplicateReview.Groups)
	}
	group := preview.DuplicateReview.Groups[0]
	component := preview.DuplicateReview.CandidateComponents[0]
	if len(group.IdentifierConflicts) != 0 {
		t.Fatalf("component evidence duplicated onto group: %+v", group.IdentifierConflicts)
	}
	if group.ConnectedComponent == nil || *group.ConnectedComponent != 0 {
		t.Fatalf("missing component link: %+v", group)
	}
	if len(group.Reasons) == 0 || group.Reasons[0] != group.Reason || strings.Contains(strings.ToLower(strings.Join(group.Reasons, " ")), "identical validated doi") {
		t.Fatalf("stale group reason: %+v", group)
	}
	if len(component.Reasons) == 0 || component.Reasons[0] != component.Reason || strings.Contains(strings.ToLower(strings.Join(component.Reasons, " ")), "require researcher approval") {
		t.Fatalf("stale component reason: %+v", component)
	}
	if len(component.IdentifierConflicts) != 1 || len(component.IdentifierConflicts[0].Values) != 3 {
		t.Fatalf("component provenance: %+v", component.IdentifierConflicts)
	}
	if len(preview.DuplicateReview.CandidateComponents) != 1 || len(preview.DuplicateReview.CandidateComponents[0].Members) != 4 {
		t.Fatalf("component: %+v", preview.DuplicateReview.CandidateComponents)
	}
}
func TestCorpusPreviewEligibleGroupsAndCandidates(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "positive", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "positive")
	record := func(doi string) string {
		return "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\n" + doi + "ER  -\n"
	}
	data := record("DO  - 10.1000/a\n") + record("DO  - 10.1000/a\n") + record("")
	_, err = store.StageSource(ctx, actor, ws.ID, review, "stage", "positive", "positive.ris", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.DuplicateReview.Groups) != 1 || preview.DuplicateReview.Groups[0].Disposition != workspace.DuplicateAutomatic {
		t.Fatalf("group: %+v", preview.DuplicateReview.Groups)
	}
	if len(preview.DuplicateReview.CandidateComponents) != 1 || preview.DuplicateReview.CandidateComponents[0].Disposition != workspace.DuplicateBulkReview || len(preview.DuplicateReview.CandidateComponents[0].Members) != 3 {
		t.Fatalf("component: %+v", preview.DuplicateReview.CandidateComponents)
	}
}
func TestCorpusPreviewRetainsRecordDiagnostics(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "diagnostic", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "diagnostic")
	record := "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\n"
	data := record + "ER  -\n" + record + "PY  - 2025\nER  -\n"
	_, err = store.StageSource(ctx, actor, ws.ID, review, "stage", "diagnostic", "diagnostic.ris", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	group := preview.DuplicateReview.Groups[0]
	if group.Disposition != workspace.DuplicateIndividualReview || group.Reason != "source diagnostic IMPORT_MULTIPLE_VALUES requires individual review" {
		t.Fatalf("group %+v", group)
	}
	if len(preview.DuplicateReview.Occurrences[1].Diagnostics) != 1 || preview.DuplicateReview.Occurrences[1].Diagnostics[0].Code != "IMPORT_MULTIPLE_VALUES" {
		t.Fatalf("diagnostics %+v", preview.DuplicateReview.Occurrences[1])
	}
}
func TestCorpusPreviewTruncatedAssessmentIsConservative(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "truncated-assessment", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "truncated-assessment")
	record := "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nER  -\n"
	_, err = store.StageSource(ctx, actor, ws.ID, review, "stage", "Synthetic", "test.ris", []byte(strings.Repeat(record, 143)))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.DuplicateReview.CandidateListIncomplete || len(preview.DuplicateReview.CandidateComponents) != 1 {
		t.Fatalf("truncated %+v", preview.DuplicateReview)
	}
	component := preview.DuplicateReview.CandidateComponents[0]
	if len(component.Members) != 143 || component.Disposition != workspace.DuplicateIndividualReview || component.Reason != "candidate list truncated; connected evidence is incomplete" {
		t.Fatalf("component %+v", component)
	}
}
func TestCorpusSourceDiagnosticsAreSerializedOnce(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "source-warnings", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "source-warnings")
	var data strings.Builder
	data.WriteString(strings.Repeat("ER  -\n", 300))
	for i := 0; i < 300; i++ {
		doi := fmt.Sprintf("10.1000/item%d", i)
		if i == 1 {
			doi = "10.1000/item0"
		}
		fmt.Fprintf(&data, "TY  - JOUR\nTI  - Study %d\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - %s\nER  -\n", i, doi)
	}
	staged, err := store.StageSource(ctx, actor, ws.ID, review, "stage", "Warnings", "warnings.ris", []byte(data.String()))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	reviewData := preview.DuplicateReview
	if len(reviewData.SourceDiagnostics) != 1 || reviewData.SourceDiagnostics[0].SourceID != staged.ID || len(reviewData.SourceDiagnostics[0].Diagnostics) != 300 {
		t.Fatalf("source diagnostics: %+v", reviewData.SourceDiagnostics)
	}
	for _, item := range reviewData.Occurrences {
		if len(item.Diagnostics) != 0 {
			t.Fatalf("source warning repeated on occurrence: %+v", item)
		}
	}
	if len(reviewData.Groups) != 1 || reviewData.Groups[0].Disposition != workspace.DuplicateIndividualReview || !strings.Contains(reviewData.Groups[0].Reason, "source diagnostic") {
		t.Fatalf("classification: %+v", reviewData.Groups)
	}
	raw, err := json.Marshal(reviewData)
	if err != nil {
		t.Fatal(err)
	}
	if count := bytes.Count(raw, []byte("IMPORT_UNEXPECTED_END")); count != 302 {
		t.Fatalf("warnings repeated %d times", count)
	}
	full, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("300 source warnings, 300 occurrences, assessment bytes=%d, full preview bytes=%d", len(raw), len(full))
	if len(full) > 1000000 {
		t.Fatalf("unexpected full preview size %d bytes", len(full))
	}
	if len(raw) > 1000000 {
		t.Fatalf("unexpected preview size %d bytes", len(raw))
	}
}
func TestCorpusPreviewKeepsHarmlessDiagnosticWithoutBlocking(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "harmless", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "harmless")
	base := "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\n"
	data := base + "AB  - First sentence.\nSecond sentence.\nER  -\n" + base + "ER  -\n"
	_, err = store.StageSource(ctx, actor, ws.ID, review, "stage", "Synthetic", "test.ris", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.DuplicateReview.Occurrences[0].Diagnostics) != 1 || preview.DuplicateReview.Occurrences[0].Diagnostics[0].Code != "IMPORT_RIS_ABSTRACT_CONTINUATION" {
		t.Fatal("recovery diagnostic lost")
	}
	if len(preview.DuplicateReview.Groups[0].Notes) != 1 || !strings.Contains(preview.DuplicateReview.Groups[0].Notes[0], "non-blocking") {
		t.Fatal("non-blocking diagnostic explanation missing")
	}
	if len(preview.DuplicateReview.Groups) != 1 || preview.DuplicateReview.Groups[0].Disposition != workspace.DuplicateAutomatic {
		t.Fatalf("harmless diagnostic blocked assessment: %+v", preview.DuplicateReview.Groups)
	}
}
func TestCorpusPreviewRetainsConflictsAlongsideDiagnostics(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "all-evidence", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "all-evidence")
	record := func(doi string) string {
		return "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - " + doi + "\nER  -\n"
	}
	_, err = store.StageSource(ctx, actor, ws.ID, review, "stage", "Synthetic", "test.ris", []byte("ER  -\n"+record("10.1000/a")+record("10.1000/b")))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.DuplicateReview.CandidateComponents) != 1 {
		t.Fatalf("candidate components %+v", preview.DuplicateReview)
	}
	group := preview.DuplicateReview.CandidateComponents[0]
	if group.Disposition != workspace.DuplicateIndividualReview || len(group.IdentifierConflicts) != 1 || group.IdentifierConflicts[0].Kind != "doi" || len(group.IdentifierConflicts[0].Values) != 2 {
		t.Fatalf("conflicts %+v", group)
	}
	foundDiagnostic, foundConflict := false, false
	for _, reason := range group.Reasons {
		if strings.Contains(reason, "IMPORT_UNEXPECTED_END") {
			foundDiagnostic = true
		}
		if strings.Contains(reason, "conflicting doi") {
			foundConflict = true
		}
	}
	if !foundDiagnostic || !foundConflict {
		t.Fatalf("reasons %+v", group.Reasons)
	}
}
func TestCorpusPreviewExposesConflictingExpandedNames(t *testing.T) {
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
	ws, err := store.Create(ctx, actor, "authors", "Synthetic")
	if err != nil {
		t.Fatal(err)
	}
	review, _, _ := confirmedReviewForCorpus(t, store, actor, ws.ID, "authors")
	record := func(name string) string {
		return "PMID- 123\nTI  - Study\nFAU - Lee, " + name + "\nAU  - Lee J\nDP  - 2024\nJT  - Journal\nPT  - Journal Article\nAID - 10.1000/a [doi]\n\n"
	}
	source, err := store.StageSource(ctx, actor, ws.ID, review, "stage", "Names", "authors.nbib", []byte(record("Jane")+record("John")))
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.PreviewCorpus(ctx, actor, ws.ID, review)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.DuplicateReview.Groups) != 1 {
		t.Fatalf("groups: %+v", preview.DuplicateReview)
	}
	group := preview.DuplicateReview.Groups[0]
	if group.Disposition != workspace.DuplicateIndividualReview || group.Reason != "different author lists" || len(group.AuthorConflicts) != 2 ||
		group.AuthorConflicts[0].Ref != source.Records[0].OccurrenceRef || group.AuthorConflicts[0].Authors[0] != "Lee, Jane" ||
		group.AuthorConflicts[1].Ref != source.Records[1].OccurrenceRef || group.AuthorConflicts[1].Authors[0] != "Lee, John" {
		t.Fatalf("author evidence: %+v", group)
	}
}
