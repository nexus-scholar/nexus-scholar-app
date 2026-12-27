package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nexus-scholar/scholar-corpus/corpus"
)

// Optional, verified public examples. See docs/duplicate-resolution-measurement.md.
func TestDuplicateReviewPublicImports(t *testing.T) {
	root := os.Getenv("NEXUS_PUBLIC_CORPUS_SAMPLES")
	if root == "" {
		t.Skip("public samples not supplied")
	}
	fixtures := []struct{ name, sha string }{
		{"pubmed.nbib", "6bb60aa548645f222e468ea1260ca8f83312676df78f0587e9e4da100e4fdb69"},
		{"scopus.ris", "4c9ccbc2055162747bb050a43a679f76323ca492368e2026fa2088c7648b2b8a"},
		{"wos.ris", "4b7fff35c568a4875db96d2d9031d21dc17a9df028f026f274d51c93c1114aac"},
	}
	ctx, s, actor, w, d := acceptanceProtocolFixture(t)
	prev, err := s.CreatePreview(ctx, actor, w.ID, d.ID, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := s.ConfirmDraft(ctx, actor, w.ID, d.ID, "measure", prev.ID, prev.Fingerprint, prev.RequiredAcknowledgments)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fixtures {
		raw, err := os.ReadFile(filepath.Join(root, f.name))
		if err != nil {
			t.Fatal(err)
		}
		if digest(raw) != f.sha {
			t.Fatalf("unexpected content: %s", f.name)
		}
		parsed, err := corpus.Parse(f.name, raw)
		if err != nil {
			t.Fatal(err)
		}
		both, differ := 0, 0
		for _, r := range parsed.Records {
			var a, b []string
			for _, field := range r.Fields {
				switch field.Tag {
				case "AU":
					a = append(a, foldDuplicateValue(field.Value))
				case "FAU":
					b = append(b, foldDuplicateValue(field.Value))
				}
			}
			if len(a) > 0 && len(b) > 0 {
				both++
				if len(a) != len(b) {
					differ++
				} else {
					for i := range a {
						if a[i] != b[i] {
							differ++
							break
						}
					}
				}
			}
		}
		_, err = s.StageSource(ctx, actor, w.ID, confirmed.ReviewID, f.name, f.name, f.name, raw)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("source=%s records=%d diagnostics=%d au_fau_both=%d au_fau_differ=%d", f.name, len(parsed.Records), len(parsed.Diagnostics), both, differ)
	}
	result, err := s.PreviewCorpus(ctx, actor, w.ID, confirmed.ReviewID)
	if err != nil {
		t.Fatal(err)
	}
	for kind, items := range map[string][]DuplicateReviewGroup{"groups": result.DuplicateReview.Groups, "components": result.DuplicateReview.CandidateComponents} {
		counts := map[DuplicateDisposition]int{}
		reasons := map[string]int{}
		for _, item := range items {
			counts[item.Disposition]++
			reasons[item.Reason]++
		}
		t.Logf("%s=%d counts=%v reasons=%v", kind, len(items), counts, reasons)
	}
	missingVenue, missingType, missingAuthors, missingYear, harmless, blocking := 0, 0, 0, 0, 0, 0
	for _, e := range result.DuplicateReview.Occurrences {
		if _, ok := duplicateVenue(e.Record.Fields); !ok {
			missingVenue++
		}
		if _, ok := duplicatePublicationType(e.Record.PublicationTypes); !ok {
			missingType++
		}
		if len(e.Record.Authors) == 0 {
			missingAuthors++
		}
		if e.Record.Year == nil {
			missingYear++
		}
		for _, d := range e.Diagnostics {
			if duplicateDiagnosticBlocks(d) {
				blocking++
			} else {
				harmless++
			}
		}
	}
	t.Logf("occurrences=%d missing_or_conflicting_venue=%d missing_or_conflicting_type=%d missing_authors=%d missing_year=%d record_diagnostics_harmless=%d record_diagnostics_blocking=%d", len(result.DuplicateReview.Occurrences), missingVenue, missingType, missingAuthors, missingYear, harmless, blocking)
	evidence := map[string]DuplicateOccurrenceEvidence{}
	for _, v := range result.DuplicateReview.Occurrences {
		evidence[v.Ref] = v
	}
	withNBIB := 0
	for _, g := range result.DuplicateReview.Groups {
		for _, ref := range g.Members {
			if evidence[ref].SourceFormat == "nbib" {
				withNBIB++
				break
			}
		}
	}
	t.Logf("records=%d studies=%d candidates=%d truncated=%t groups_with_nbib=%d", result.RecordCount, result.StudyCount, len(result.Candidates), result.CandidatesTruncated, withNBIB)
}
