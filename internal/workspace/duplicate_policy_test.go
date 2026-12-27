package workspace

import (
	"github.com/nexus-scholar/scholar-corpus/corpus"
	"github.com/nexus-scholar/scholar-discovery/discovery"
	"strings"
	"testing"
)

func TestDuplicatePolicyLabeledFixtures(t *testing.T) {
	year := 2024
	record := func(doi, title, author, venue, kind string) corpus.Record {
		r := corpus.Record{Title: title, Authors: []string{author}, Year: &year, PublicationTypes: []string{kind}, Fields: []corpus.Field{{Tag: "JO", Value: venue}}}
		if doi != "" {
			r.Identifiers = []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: doi}}
		}
		return r
	}
	a := record("10.1000/a", "Weed study", "Rossi", "Journal", "article")
	same := record("https://doi.org/10.1000/A", "Weed study", "Rossi", "Journal", "article")
	otherDOI := record("10.1000/b", "Weed study", "Rossi", "Journal", "article")
	noDOI := record("", "Weed study", "Rossi", "Journal", "article")
	version := record("10.1000/a", "Weed study", "Rossi", "Journal", "preprint")
	missing := record("10.1000/a", "Weed study", "Rossi", "", "article")
	cases := []struct {
		name    string
		records []corpus.Record
		want    DuplicateDisposition
	}{
		{"same doi consistent", []corpus.Record{a, same}, DuplicateAutomatic},
		{"strong no doi", []corpus.Record{a, noDOI}, DuplicateBulkReview},
		{"identifier conflict", []corpus.Record{a, otherDOI}, DuplicateIndividualReview},
		{"version conflict", []corpus.Record{a, version}, DuplicateIndividualReview},
		{"missing venue", []corpus.Record{a, missing}, DuplicateIndividualReview},
		{"transitive bridge", []corpus.Record{a, noDOI, otherDOI}, DuplicateIndividualReview},
		{"one member", []corpus.Record{a}, DuplicateIndividualReview},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyDuplicateGroup(tc.records)
			if got.Disposition != tc.want || got.RuleVersion == "" || got.Reason == "" {
				t.Fatalf("got %+v want %s", got, tc.want)
			}
		})
	}
}
func TestDuplicatePolicyConflictsAndOrder(t *testing.T) {
	year, otherYear := 2024, 2025
	base := corpus.Record{Title: "Study", Authors: []string{"Lee"}, Year: &year, PublicationTypes: []string{"article"}, Fields: []corpus.Field{{Tag: "JO", Value: "Journal"}}, Identifiers: []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: "10.1000/a"}, {Kind: corpus.IdentifierPMID, Value: "123"}}}
	cases := []struct {
		name string
		edit func(*corpus.Record)
	}{
		{"conflicting PMID", func(r *corpus.Record) {
			r.Identifiers = append(r.Identifiers, corpus.Identifier{Kind: corpus.IdentifierPMID, Value: "456"})
		}},
		{"invalid DOI", func(r *corpus.Record) {
			r.Identifiers = []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: "10.1/bad"}}
		}},
		{"multiple DOI", func(r *corpus.Record) {
			r.Identifiers = append(r.Identifiers, corpus.Identifier{Kind: corpus.IdentifierDOI, Value: "10.1000/b"})
		}},
		{"different year", func(r *corpus.Record) { r.Year = &otherYear }},
		{"different author", func(r *corpus.Record) { r.Authors = []string{"Chen"} }},
		{"conflicting venue", func(r *corpus.Record) { r.Fields = append(r.Fields, corpus.Field{Tag: "JF", Value: "Other"}) }},
		{"missing type", func(r *corpus.Record) { r.PublicationTypes = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := base
			b.Identifiers = append([]corpus.Identifier(nil), base.Identifiers...)
			b.Fields = append([]corpus.Field(nil), base.Fields...)
			tc.edit(&b)
			for _, group := range [][]corpus.Record{{base, b}, {b, base}} {
				if got := classifyDuplicateGroup(group); got.Disposition != DuplicateIndividualReview {
					t.Fatalf("conflict classified %+v", got)
				}
			}
		})
	}
}
func TestDuplicatePolicyPIIConflict(t *testing.T) {
	year := 2024
	first := corpus.Record{Title: "Study", Authors: []string{"Lee"}, Year: &year, PublicationTypes: []string{"article"}, Fields: []corpus.Field{{Tag: "JO", Value: "Journal"}}, Identifiers: []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: "10.1000/a"}, {Kind: corpus.IdentifierPII, Value: "S123"}}}
	second := first
	second.Identifiers = []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: "10.1000/a"}, {Kind: corpus.IdentifierPII, Value: "S456"}}
	if got := classifyDuplicateGroup([]corpus.Record{first, second}); got.Disposition != DuplicateIndividualReview {
		t.Fatalf("conflicting PII: %+v", got)
	}
}
func TestDuplicatePolicyMetadataCoverage(t *testing.T) {
	fixtures := []struct{ name, file, raw string }{
		{"RIS", "sample.ris", "TY  - JOUR\nTI  - Weed study\nAU  - Rossi\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\nER  -\n"},
		{"NBIB", "sample.nbib", "PMID- 123\nTI  - Weed study\nFAU - Rossi\nDP  - 2024\nJT  - Journal\nPT  - Journal Article\nAID - 10.1000/a [doi]\nAID - S123 [pii]\n\n"},
	}
	for _, tc := range fixtures {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := corpus.Parse(tc.file, []byte(tc.raw))
			if err != nil || len(parsed.Records) != 1 {
				t.Fatalf("parse: %+v %v", parsed, err)
			}
			r := parsed.Records[0]
			if tc.name == "NBIB" {
				found := false
				for _, id := range r.Identifiers {
					if id.Kind == corpus.IdentifierPII && id.Value == "S123" {
						found = true
					}
				}
				if !found {
					t.Fatalf("NBIB PII missing: %+v", r.Identifiers)
				}
			}
			venue, ok := duplicateVenue(r.Fields)
			kind, hasType := duplicatePublicationType(r.PublicationTypes)
			if !ok || venue != "journal" || !hasType || kind == "" {
				t.Fatalf("parser evidence: fields=%+v types=%+v", r.Fields, r.PublicationTypes)
			}
			if got := classifyDuplicateGroup([]corpus.Record{r, r}); got.Disposition != DuplicateAutomatic {
				t.Fatalf("parsed pair: %+v", got)
			}
		})
	}
	year := 2024
	d := DiscoveryOccurrence{Ordinal: 0, Record: discovery.Record{Title: "Weed study", Authors: []string{"Rossi"}, Year: &year, DOI: "10.1000/a", Venue: "Journal", Type: "article"}}
	mapped := discoveryInput(d)
	if mapped.Title != d.Record.Title || len(mapped.PublicationTypes) != 1 {
		t.Fatalf("mapping %+v", mapped)
	}
	if _, ok := duplicateVenue(mapped.Fields); ok {
		t.Fatal("current Discovery mapping unexpectedly supplies venue fields")
	}
	if got := classifyDuplicateGroup([]corpus.Record{mapped, mapped}); got.Disposition != DuplicateIndividualReview {
		t.Fatalf("missing mapped venue: %+v", got)
	}
}
func TestDuplicatePolicyUnsupportedIdentifierFailsClosed(t *testing.T) {
	year := 2024
	r := corpus.Record{Title: "Study", Authors: []string{"Lee"}, Year: &year, PublicationTypes: []string{"article"}, Fields: []corpus.Field{{Tag: "JO", Value: "Journal"}}, Identifiers: []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: "10.1000/a"}, {Kind: "other", Value: "x"}}}
	if got := classifyDuplicateGroup([]corpus.Record{r, r}); got.Disposition != DuplicateIndividualReview {
		t.Fatalf("unsupported identifier: %+v", got)
	}
}
func TestDuplicatePolicyParsedContradictions(t *testing.T) {
	clean := "TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nDO  - 10.1000/a\nER  -\n"
	for _, tc := range []struct{ name, extra string }{{"year", "PY  - 2025\n"}, {"title", "T1  - Different title\n"}, {"alternate year", "Y1  - 2025\n"}, {"abstract", "AB  - First\nAB  - Different\n"}, {"author lists", "A1  - Other\n"}} {
		t.Run(tc.name, func(t *testing.T) {
			a, err := corpus.Parse("clean.ris", []byte(clean))
			if err != nil {
				t.Fatal(err)
			}
			b, err := corpus.Parse("conflict.ris", []byte(strings.Replace(clean, "ER  -", tc.extra+"ER  -", 1)))
			if err != nil {
				t.Fatal(err)
			}
			if got := classifyDuplicateGroup([]corpus.Record{a.Records[0], b.Records[0]}); got.Disposition != DuplicateIndividualReview {
				t.Fatalf("contradictory fields: %+v; diagnostics %+v", got, b.Diagnostics)
			}
		})
	}
}

func TestDuplicatePolicyPMIDNormalization(t *testing.T) {
	year := 2024
	a := corpus.Record{Title: "Study", Authors: []string{"Lee"}, Year: &year, PublicationTypes: []string{"article"}, Fields: []corpus.Field{{Tag: "JO", Value: "Journal"}}, Identifiers: []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: "10.1000/a"}, {Kind: corpus.IdentifierPMID, Value: "00123"}}}
	b := a
	b.Identifiers = []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: "10.1000/a"}, {Kind: corpus.IdentifierPMID, Value: "123"}}
	if got := classifyDuplicateGroup([]corpus.Record{a, b}); got.Disposition != DuplicateAutomatic {
		t.Fatalf("equivalent PMID: %+v", got)
	}
	b.Identifiers[1].Value = "000"
	if got := classifyDuplicateGroup([]corpus.Record{a, b}); got.Disposition != DuplicateIndividualReview {
		t.Fatalf("zero PMID: %+v", got)
	}
}
func TestDuplicatePolicyParsedNBIBContradictions(t *testing.T) {
	clean := "PMID- 000123\nTI  - Study\nFAU - Lee\nDP  - 2024\nJT  - Journal\nPT  - Journal Article\nAID - 10.1000/a [doi]\n\n"
	for _, extra := range []string{"TI  - Different\n", "DP  - 2025\n", "FAU - Other\n"} {
		a, err := corpus.Parse("clean.nbib", []byte(clean))
		if err != nil {
			t.Fatal(err)
		}
		b, err := corpus.Parse("conflict.nbib", []byte(strings.Replace(clean, "JT  -", extra+"JT  -", 1)))
		if err != nil {
			t.Fatal(err)
		}
		if got := classifyDuplicateGroup([]corpus.Record{a.Records[0], b.Records[0]}); got.Disposition != DuplicateIndividualReview {
			t.Fatalf("extra %q: %+v", extra, got)
		}
	}
}
func TestDuplicatePolicyRejectsProjectionMismatch(t *testing.T) {
	parsed, err := corpus.Parse("sample.ris", []byte("TY  - JOUR\nTI  - Study\nAU  - Lee\nPY  - 2024\nJO  - Journal\nAB  - Text\nDO  - 10.1000/a\nER  -\n"))
	if err != nil || len(parsed.Records) != 1 {
		t.Fatal(err)
	}
	original := parsed.Records[0]
	year := 2025
	changed := original
	changed.Year = &year
	if got := classifyDuplicateGroup([]corpus.Record{changed, changed}); got.Disposition != DuplicateIndividualReview {
		t.Fatalf("year projection: %+v", got)
	}
	changed = original
	changed.Abstract = "Different"
	if got := classifyDuplicateGroup([]corpus.Record{changed, changed}); got.Disposition != DuplicateIndividualReview {
		t.Fatalf("abstract projection: %+v", got)
	}
}
func TestAdvisoryAuthorEvidence(t *testing.T) {
	for _, tc := range []struct{ left, right, want string }{
		{"Lee J", "Lee, Jane", "compatible initials; identity remains ambiguous"},
		{"Lee J", "Lee, John", "compatible initials; identity remains ambiguous"},
		{"Lee J", "Li, Jane", "source author lists differ"},
		{"Team Alpha", "Team Alpha, Research", "source author lists differ"},
		{"李 J", "李, Jane", "source author lists differ"},
		{"Lee J", "Lee,", "source author lists differ"},
	} {
		t.Run(tc.left+"/"+tc.right, func(t *testing.T) {
			r := corpus.Record{Authors: []string{tc.right}, Fields: []corpus.Field{{Tag: "AU", Value: tc.left}, {Tag: "FAU", Value: tc.right}}}
			if got := duplicateFieldConflict(r); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestAdvisoryTitlePreservesMeaning(t *testing.T) {
	for _, tc := range []struct {
		a, b  string
		equal bool
	}{
		{"Effect of X", "effect of x", true},
		{"Effect of X", "Effect of X in mice", false},
		{"Drug A versus B", "Drug B versus A", false},
		{"HER2+", "HER2-", false},
		{"Phase 2", "Phase 3", false},
	} {
		if got := duplicateTitleEqual(tc.a, tc.b); got != tc.equal {
			t.Errorf("%q %q got %v", tc.a, tc.b, got)
		}
	}
}
func TestAdvisoryDiagnosticClassification(t *testing.T) {
	if duplicateDiagnosticBlocks(corpus.Diagnostic{Code: corpus.DiagRISAbstractContinuation}) {
		t.Fatal("abstract recovery should remain visible but not block identity")
	}
	for _, code := range []string{corpus.DiagMultipleValues, corpus.DiagIdentifierConflict, corpus.DiagBadTag, "UNKNOWN"} {
		if !duplicateDiagnosticBlocks(corpus.Diagnostic{Code: code}) {
			t.Fatalf("unsafe diagnostic %q", code)
		}
	}
}
func TestAdvisoryAuthorOrderAndConflictingExpansions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fields []corpus.Field
	}{
		{"expanded collision", []corpus.Field{{Tag: "AU", Value: "Lee J"}, {Tag: "FAU", Value: "Lee, Jane"}, {Tag: "A1", Value: "Lee, John"}}},
		{"reordered", []corpus.Field{{Tag: "AU", Value: "Lee J"}, {Tag: "AU", Value: "Chen A"}, {Tag: "FAU", Value: "Chen, Alice"}, {Tag: "FAU", Value: "Lee, Jane"}}},
		{"omitted", []corpus.Field{{Tag: "AU", Value: "Lee J"}, {Tag: "FAU", Value: "Lee, Jane"}, {Tag: "FAU", Value: "Chen, Alice"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := corpus.Record{Authors: []string{"Lee, Jane"}, Fields: tc.fields}
			for i := 0; i < 20; i++ {
				if got := duplicateFieldConflict(r); got != "source author lists differ" {
					t.Fatalf("ambiguous or unstable conflict: %s", got)
				}
			}
		})
	}
}

func TestAdvisoryIdentifierConflictsRetainAllSources(t *testing.T) {
	records := map[string]DuplicateOccurrenceEvidence{
		"a": {Record: corpus.Record{Identifiers: []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: "10.1000/a"}, {Kind: corpus.IdentifierPMID, Value: "00123"}}}},
		"b": {Record: corpus.Record{}},
		"c": {Record: corpus.Record{Identifiers: []corpus.Identifier{{Kind: corpus.IdentifierDOI, Value: "10.1000/b"}, {Kind: corpus.IdentifierPMID, Value: "123"}}}},
	}
	conflicts := duplicateIdentifierConflicts([]string{"a", "b", "c"}, records)
	if len(conflicts) != 1 || conflicts[0].Kind != "doi" || len(conflicts[0].Values) != 2 || conflicts[0].Values[0].Ref != "a" || conflicts[0].Values[1].Ref != "c" {
		t.Fatalf("lost identifier evidence: %+v", conflicts)
	}
}
func TestDuplicatePolicyChecksExpandedNamesBeforeInitialAmbiguity(t *testing.T) {
	makeRecord := func(name string) corpus.Record {
		input := "PMID- 123\nTI  - Study\nFAU - Lee, " + name + "\nAU  - Lee J\nDP  - 2024\nJT  - Journal\nPT  - Journal Article\nAID - 10.1000/a [doi]\n\n"
		parsed, err := corpus.Parse("test.nbib", []byte(input))
		if err != nil || len(parsed.Records) != 1 {
			t.Fatal(err)
		}
		return parsed.Records[0]
	}
	jane, john := makeRecord("Jane"), makeRecord("John")
	if got := classifyDuplicateGroup([]corpus.Record{jane, john}); got.Disposition != DuplicateIndividualReview || got.Reason != "different author lists" {
		t.Fatalf("expanded conflict: %+v", got)
	}
	if got := classifyDuplicateGroup([]corpus.Record{jane, jane}); got.Disposition != DuplicateIndividualReview || got.Reason != "compatible initials; identity remains ambiguous" {
		t.Fatalf("matching names: %+v", got)
	}
}
func TestBlockDuplicateGroupRemovesEligibilityAndPrioritizesBlockingReason(t *testing.T) {
	for _, disposition := range []DuplicateDisposition{DuplicateAutomatic, DuplicateBulkReview} {
		group := DuplicateReviewGroup{Disposition: disposition, Reason: "eligible", Reasons: []string{"eligible"}}
		blockDuplicateGroup(&group, "identifier conflict")
		if group.Reason != "identifier conflict" || len(group.Reasons) != 1 || group.Reasons[0] != "identifier conflict" || group.Disposition != DuplicateIndividualReview {
			t.Fatalf("stale eligibility: %+v", group)
		}
	}
	group := DuplicateReviewGroup{Disposition: DuplicateIndividualReview, Reason: "missing year", Reasons: []string{"missing year"}}
	blockDuplicateGroup(&group, "identifier conflict")
	if len(group.Reasons) != 2 || group.Reasons[0] != "identifier conflict" || group.Reasons[1] != "missing year" {
		t.Fatalf("lost blocking details: %+v", group)
	}
}
