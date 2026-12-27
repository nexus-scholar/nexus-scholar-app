package workspace

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/nexus-scholar/scholar-corpus/corpus"
)

type DuplicateDisposition string

const (
	DuplicateAutomatic        DuplicateDisposition = "automatic_eligible"
	DuplicateBulkReview       DuplicateDisposition = "bulk_review_eligible"
	DuplicateIndividualReview DuplicateDisposition = "individual_review"
	duplicatePolicyVersion                         = "nexus-duplicate-policy-v2"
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
		result.Reason = "fewer than two records"
		return result
	}
	var title, author, venue, kind, doi, pmid, pii string
	var authors []string
	var year int
	allDOI := true
	ambiguousSourceAuthors := false
	for i, r := range records {
		if reason := duplicateFieldConflict(r); reason != "" {
			if reason == "compatible initials; identity remains ambiguous" {
				ambiguousSourceAuthors = true
			} else {
				result.Reason = reason
				return result
			}
		}
		name := foldDuplicateValue(r.Title)
		if len(r.Authors) == 0 || r.Year == nil {
			result.Reason = "missing author or year"
			return result
		}
		first := foldDuplicateValue(r.Authors[0])
		if i == 0 {
			authors = append([]string(nil), r.Authors...)
		} else if len(authors) != len(r.Authors) {
			result.Reason = "different author lists"
			return result
		}
		ambiguousAuthor := false
		for j := range authors {
			left, right := foldDuplicateValue(authors[j]), foldDuplicateValue(r.Authors[j])
			if left == "" || right == "" {
				result.Reason = "missing author name"
				return result
			}
			if left != right {
				if !initialsCompatible(left, right) {
					result.Reason = "different author lists"
					return result
				}
				ambiguousAuthor = true
			}
		}
		if ambiguousAuthor {
			result.Reason = "compatible initials; identity remains ambiguous"
			return result
		}
		journal, ok := duplicateVenue(r.Fields)
		publication, validType := duplicatePublicationType(r.PublicationTypes)
		if name == "" || first == "" || !ok || !validType || *r.Year < 1 || *r.Year > 9999 {
			result.Reason = "missing or conflicting title, year, venue or publication type"
			return result
		}
		if i == 0 {
			title, author, venue, kind, year = name, first, journal, publication, *r.Year
		} else {
			switch {
			case !duplicateTitleEqual(title, name):
				result.Reason = "titles differ across records"
			case author != first:
				result.Reason = "first authors differ across records"
			case year != *r.Year:
				result.Reason = "publication years differ across records"
			case venue != journal:
				result.Reason = "venues differ across records"
			case kind != publication:
				result.Reason = "publication types differ across records"
			default:
				break
			}
			if !duplicateTitleEqual(title, name) || author != first || venue != journal || kind != publication || year != *r.Year {
				return result
			}
		}
		recordDOI := ""
		for _, id := range r.Identifiers {
			switch id.Kind {
			case corpus.IdentifierDOI:
				normalized := corpus.NormalizeDOI(id.Value)
				result.Reason = "invalid or conflicting DOI"
				if normalized == "" || (recordDOI != "" && recordDOI != normalized) || (doi != "" && doi != normalized) {
					return result
				}
				recordDOI, doi = normalized, normalized
			case corpus.IdentifierPMID:
				normalized := strings.TrimSpace(id.Value)
				result.Reason = "invalid or conflicting PMID"
				if normalized == "" || strings.Trim(normalized, "0123456789") != "" {
					return result
				}
				normalized = strings.TrimLeft(normalized, "0")
				if normalized == "" || (pmid != "" && pmid != normalized) {
					return result
				}
				pmid = normalized
			case corpus.IdentifierPII:
				normalized := strings.ToLower(strings.TrimSpace(id.Value))
				result.Reason = "invalid or conflicting PII"
				if normalized == "" || (pii != "" && pii != normalized) {
					return result
				}
				pii = normalized
			default:
				result.Reason = "unsupported identifier kind"
				return result
			}
		}
		if recordDOI == "" {
			allDOI = false
		}
	}
	if ambiguousSourceAuthors {
		result.Reason = "compatible initials; identity remains ambiguous"
		return result
	}
	if allDOI {
		result.Disposition = DuplicateAutomatic
		result.Reason = "identical validated DOI and consistent title, complete author list, year, venue and publication type"
	} else {
		result.Disposition = DuplicateBulkReview
		result.Reason = "consistent title, complete author list, year, venue and publication type require researcher approval"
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

var duplicateYearPattern = regexp.MustCompile("(?:^|[^0-9])([0-9]{4})(?:[^0-9]|$)")

// Check every preserved scalar field, including alternatives discarded by the
// parser projection. Strict equality is conservative for differently formatted
// but potentially equivalent values.
func duplicateFieldConflict(record corpus.Record) string {
	scalars := map[string]string{}
	authorLists := map[string][]string{}
	for _, field := range record.Fields {
		tag := strings.ToUpper(strings.TrimSpace(field.Tag))
		value := foldDuplicateValue(field.Value)
		if value == "" {
			if tag == "AU" || tag == "A1" || tag == "FAU" {
				return "missing source author name"
			}
			continue
		}
		var group string
		switch tag {
		case "TI", "T1", "CT":
			group = "title"
		case "PY", "Y1", "DP":
			group = "year"
		case "AB", "N2":
			group = "abstract"
		case "AU", "A1", "FAU":
			authorLists[tag] = append(authorLists[tag], value)
			continue
		default:
			continue
		}
		if previous := scalars[group]; previous != "" && previous != value {
			return "conflicting source " + group + " fields"
		}
		scalars[group] = value
	}
	var authors []string
	keys := make([]string, 0, len(authorLists))
	for key := range authorLists {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	ambiguous := false
	for i, key := range keys {
		list := authorLists[key]
		if i == 0 {
			authors = list
		}
		for j := 0; j < i; j++ {
			other := authorLists[keys[j]]
			if len(other) != len(list) {
				return "source author lists differ"
			}
			for k := range list {
				if other[k] != list[k] {
					if !initialsCompatible(other[k], list[k]) {
						return "source author lists differ"
					}
					ambiguous = true
				}
			}
		}
	}
	if ambiguous {
		return "compatible initials; identity remains ambiguous"
	}
	if value := scalars["year"]; value != "" {
		match := duplicateYearPattern.FindStringSubmatch(value)
		if len(match) != 2 || record.Year == nil || match[1] != strconv.Itoa(*record.Year) {
			return "source year differs from parsed year"
		}
	}
	if value := scalars["abstract"]; value != "" && value != foldDuplicateValue(record.Abstract) {
		return "source abstract differs from parsed abstract"
	}
	if title := scalars["title"]; title != "" && title != foldDuplicateValue(record.Title) {
		return "source title differs from parsed title"
	}
	if len(authors) > 0 && (len(record.Authors) != len(authors)) {
		return "source authors differ from parsed authors"
	}
	for i := range authors {
		if foldDuplicateValue(record.Authors[i]) != authors[i] {
			return "source authors differ from parsed authors"
		}
	}
	return ""
}

// Exact case and whitespace folding only. Punctuation, order and all words
// remain significant, including signs, numbers and population qualifiers.
func duplicateTitleEqual(a, b string) bool { return foldDuplicateValue(a) == foldDuplicateValue(b) }

// Initial compatibility is not identity. Only a narrow ASCII representation
// is recognized and callers always keep the case for individual review.
func initialsCompatible(a, b string) bool {
	return initialsOneWay(a, b) || initialsOneWay(b, a)
}

func initialsOneWay(short, full string) bool {
	short = foldDuplicateValue(short)
	full = foldDuplicateValue(full)
	surname, given, ok := strings.Cut(full, ",")
	if !ok || surname == "" || given == "" || strings.Contains(given, ",") {
		return false
	}
	parts := strings.Fields(short)
	if len(parts) != 2 || parts[0] != strings.TrimSpace(surname) {
		return false
	}
	initials := strings.TrimSuffix(parts[1], ".")
	if len(initials) == 0 || len(initials) > 4 {
		return false
	}
	for _, ch := range surname + initials {
		if ch < 'a' || ch > 'z' {
			return false
		}
	}
	names := strings.Fields(given)
	if len(names) != len(initials) {
		return false
	}
	for i, name := range names {
		if len(name) < 2 {
			return false
		}
		for _, ch := range name {
			if ch < 'a' || ch > 'z' {
				return false
			}
		}
		if name[0] != initials[i] {
			return false
		}
	}
	return true
}

// Unknown diagnostics fail closed. Abstract-continuation recovery is retained
// as source evidence but does not on its own contradict bibliographic identity.
func duplicateDiagnosticBlocks(d corpus.Diagnostic) bool {
	return d.Code != corpus.DiagRISAbstractContinuation
}
