package workspace

import (
	"strings"

	"github.com/nexus-scholar/scholar-corpus/corpus"
)

type DuplicateDisposition string

const (
	DuplicateAutomatic        DuplicateDisposition = "automatic_eligible"
	DuplicateBulkReview       DuplicateDisposition = "bulk_review_eligible"
	DuplicateIndividualReview DuplicateDisposition = "individual_review"
	duplicatePolicyVersion                         = "nexus-duplicate-policy-v1"
)

type duplicateAssessment struct {
	Disposition DuplicateDisposition
	RuleVersion string
	Reason      string
}

// classifyDuplicateGroup is advisory. No classification changes a group or a
// screening snapshot. Evaluate the entire proposed group to reject bridges.
func classifyDuplicateGroup(records []corpus.Record) duplicateAssessment {
	result := duplicateAssessment{Disposition: DuplicateIndividualReview, RuleVersion: duplicatePolicyVersion, Reason: "insufficient or conflicting evidence"}
	if len(records) < 2 {
		return result
	}
	var title, author, venue, kind, doi, pmid, pii string
	var year int
	allDOI := true
	for i, r := range records {
		name := foldDuplicateValue(r.Title)
		if len(r.Authors) == 0 || r.Year == nil {
			return result
		}
		first := foldDuplicateValue(r.Authors[0])
		journal, ok := duplicateVenue(r.Fields)
		publication, validType := duplicatePublicationType(r.PublicationTypes)
		if name == "" || first == "" || !ok || !validType || *r.Year < 1 || *r.Year > 9999 {
			return result
		}
		if i == 0 {
			title, author, venue, kind, year = name, first, journal, publication, *r.Year
		} else if title != name || author != first || venue != journal || kind != publication || year != *r.Year {
			return result
		}
		recordDOI := ""
		for _, id := range r.Identifiers {
			switch id.Kind {
			case corpus.IdentifierDOI:
				normalized := corpus.NormalizeDOI(id.Value)
				if normalized == "" || (recordDOI != "" && recordDOI != normalized) || (doi != "" && doi != normalized) {
					return result
				}
				recordDOI, doi = normalized, normalized
			case corpus.IdentifierPMID:
				normalized := strings.TrimSpace(id.Value)
				if normalized == "" || strings.Trim(normalized, "0123456789") != "" || (pmid != "" && pmid != normalized) {
					return result
				}
				pmid = normalized
			case corpus.IdentifierPII:
				normalized := strings.ToLower(strings.TrimSpace(id.Value))
				if normalized == "" || (pii != "" && pii != normalized) {
					return result
				}
				pii = normalized
			default:
				return result
			}
		}
		if recordDOI == "" {
			allDOI = false
		}
	}
	if allDOI {
		result.Disposition = DuplicateAutomatic
		result.Reason = "identical validated DOI and consistent title, author, year, venue and publication type"
	} else {
		result.Disposition = DuplicateBulkReview
		result.Reason = "consistent title, author, year, venue and publication type require researcher approval"
	}
	return result
}

func foldDuplicateValue(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")
}

func duplicateVenue(fields []corpus.Field) (string, bool) {
	value := ""
	for _, field := range fields {
		switch strings.ToUpper(field.Tag) {
		case "JO", "JF", "T2", "JT":
			candidate := foldDuplicateValue(field.Value)
			if candidate != "" && value != "" && value != candidate {
				return "", false
			}
			if candidate != "" {
				value = candidate
			}
		}
	}
	return value, value != ""
}

func duplicatePublicationType(types []string) (string, bool) {
	value := ""
	for _, item := range types {
		candidate := foldDuplicateValue(item)
		if candidate != "" && value != "" && value != candidate {
			return "", false
		}
		if candidate != "" {
			value = candidate
		}
	}
	return value, value != ""
}
