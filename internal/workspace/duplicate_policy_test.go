package workspace

import (
	"github.com/nexus-scholar/scholar-corpus/corpus"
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
