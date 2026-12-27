package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"sort"

	"github.com/nexus-scholar/scholar-corpus/corpus"
)

// The assessment is advisory. Neither its results nor its evidence change
// acceptance, the existing preview digest, snapshots or screening bindings.
type DuplicateReviewPreview struct {
	RuleVersion             string                        `json:"rule_version"`
	CandidateListIncomplete bool                          `json:"candidate_list_incomplete"`
	SourceDiagnostics       []DuplicateSourceDiagnostics  `json:"source_diagnostics"`
	Occurrences             []DuplicateOccurrenceEvidence `json:"occurrences"`
	Groups                  []DuplicateReviewGroup        `json:"groups"`
	CandidateComponents     []DuplicateReviewGroup        `json:"candidate_components"`
}

type DuplicateSourceDiagnostics struct {
	SourceID    string              `json:"source_id"`
	Diagnostics []corpus.Diagnostic `json:"diagnostics"`
}

type DuplicateOccurrenceEvidence struct {
	Ref          string               `json:"ref"`
	SourceID     string               `json:"source_id"`
	SourceName   string               `json:"source_name"`
	SourceSHA256 string               `json:"source_sha256"`
	SourceFormat string               `json:"source_format"`
	Position     int                  `json:"position"`
	Record       corpus.Record        `json:"record"`
	Diagnostics  []corpus.Diagnostic  `json:"diagnostics"`
	Discovery    *DiscoveryOccurrence `json:"discovery,omitempty"`
}

type DuplicateReviewGroup struct {
	Members     []string             `json:"members"`
	Disposition DuplicateDisposition `json:"disposition"`
	Reason      string               `json:"reason"`
}

func assessPreview(ctx context.Context, tx *sql.Tx, reviewID string, rows []corpusRecordRow, preview CorpusPreview) (*DuplicateReviewPreview, error) {
	sourceRows, err := tx.QueryContext(ctx, `SELECT id,file_name,format,sha256,original_bytes,discovery_run_id FROM corpus_sources WHERE review_id=? ORDER BY staging_seq`, reviewID)
	if err != nil {
		return nil, err
	}
	defer sourceRows.Close()
	type source struct {
		name, format, sha, run string
		raw                    []byte
	}
	sources := map[string]source{}
	sourceOrder := []string{}
	for sourceRows.Next() {
		var id string
		var s source
		if err := sourceRows.Scan(&id, &s.name, &s.format, &s.sha, &s.raw, &s.run); err != nil {
			return nil, err
		}
		if digest(s.raw) != s.sha {
			return nil, ErrUnavailable
		}
		sources[id] = s
		sourceOrder = append(sourceOrder, id)
	}
	if err := sourceRows.Err(); err != nil {
		return nil, err
	}
	if err := sourceRows.Close(); err != nil {
		return nil, err
	}
	type reconstructed struct {
		records     []corpus.Record
		diagnostics map[int][]corpus.Diagnostic
		discovery   []DiscoveryOccurrence
	}
	parsed := map[string]reconstructed{}
	for id, s := range sources {
		var input reconstructed
		switch s.format {
		case "ris", "nbib":
			result, err := corpus.Parse(s.name, s.raw)
			if err != nil || result.Format != s.format {
				return nil, ErrUnavailable
			}
			input.records = result.Records
			input.diagnostics = map[int][]corpus.Diagnostic{}
			for _, d := range result.Diagnostics {
				input.diagnostics[d.Position] = append(input.diagnostics[d.Position], d)
			}
		case "discovery":
			if s.run == "" || json.Unmarshal(s.raw, &input.discovery) != nil || len(input.discovery) == 0 {
				return nil, ErrUnavailable
			}
			for i, item := range input.discovery {
				if item.RunID != s.run || item.Ordinal != i {
					return nil, ErrUnavailable
				}
				r := discoveryInput(item)
				input.records = append(input.records, r)
			}
		default:
			return nil, ErrUnavailable
		}
		parsed[id] = input
	}
	result := &DuplicateReviewPreview{RuleVersion: duplicatePolicyVersion, CandidateListIncomplete: preview.CandidatesTruncated, Occurrences: []DuplicateOccurrenceEvidence{}, Groups: []DuplicateReviewGroup{}, CandidateComponents: []DuplicateReviewGroup{}}
	result.SourceDiagnostics = []DuplicateSourceDiagnostics{}
	for _, id := range sourceOrder {
		if diagnostics := parsed[id].diagnostics[0]; len(diagnostics) > 0 {
			result.SourceDiagnostics = append(result.SourceDiagnostics, DuplicateSourceDiagnostics{SourceID: id, Diagnostics: diagnostics})
		}
	}
	byRef := map[string]DuplicateOccurrenceEvidence{}
	seen := map[string]int{}
	for _, row := range rows {
		input, ok := parsed[row.record.SourceID]
		if !ok || row.record.Position < 1 || row.record.Position > len(input.records) {
			return nil, ErrUnavailable
		}
		r := input.records[row.record.Position-1]
		if r.Position != row.record.Position {
			return nil, ErrUnavailable
		}
		seen[row.record.SourceID]++
		s := sources[row.record.SourceID]
		// The staged matching projection must still describe the frozen input.
		projected := projectRecord(r, row.stagingSeq)
		projected.ID, projected.SourceID = row.record.ID, row.record.SourceID
		projected.Discovery = row.record.Discovery
		if !reflect.DeepEqual(projected, row.record) || !reflect.DeepEqual(r.Identifiers, row.identifiers) {
			return nil, ErrUnavailable
		}
		item := DuplicateOccurrenceEvidence{Ref: row.record.OccurrenceRef, SourceID: row.record.SourceID, SourceName: s.name, SourceSHA256: s.sha, SourceFormat: s.format, Position: row.record.Position, Record: r, Diagnostics: []corpus.Diagnostic{}}
		if len(input.discovery) > 0 {
			item.Discovery = &input.discovery[row.record.Position-1]
		}
		item.Diagnostics = append(item.Diagnostics, input.diagnostics[r.Position]...)
		result.Occurrences = append(result.Occurrences, item)
		byRef[item.Ref] = item
	}
	for id, input := range parsed {
		if seen[id] != len(input.records) {
			return nil, ErrUnavailable
		}
	}
	classify := func(refs []string, incomplete bool) DuplicateReviewGroup {
		members := append([]string(nil), refs...)
		sort.Strings(members)
		records := make([]corpus.Record, 0, len(members))
		for _, ref := range members {
			e, ok := byRef[ref]
			if !ok {
				return DuplicateReviewGroup{members, DuplicateIndividualReview, "missing source evidence"}
			}
			if diagnostics := parsed[e.SourceID].diagnostics[0]; len(diagnostics) > 0 {
				return DuplicateReviewGroup{members, DuplicateIndividualReview, "source diagnostic " + diagnostics[0].Code + " requires individual review"}
			}
			if len(e.Diagnostics) > 0 {
				return DuplicateReviewGroup{members, DuplicateIndividualReview, "source diagnostic " + e.Diagnostics[0].Code + " requires individual review"}
			}
			record := e.Record
			if e.Discovery != nil && e.Discovery.Record.Venue != "" {
				record.Fields = append(append([]corpus.Field(nil), record.Fields...), corpus.Field{Tag: "JO", Value: e.Discovery.Record.Venue})
			}
			records = append(records, record)
		}
		if incomplete {
			return DuplicateReviewGroup{members, DuplicateIndividualReview, "candidate list truncated; connected evidence is incomplete"}
		}
		a := classifyDuplicateGroup(records)
		return DuplicateReviewGroup{members, a.Disposition, a.Reason}
	}
	// Existing Corpus groups are proposals, even when based on a shared DOI.
	// Only non-singleton groups represent proposed automatic membership.
	groupByRef := map[string]int{}
	for i, study := range preview.Studies {
		refs := make([]string, 0, len(study.Records))
		for _, r := range study.Records {
			refs = append(refs, r.OccurrenceRef)
			groupByRef[r.OccurrenceRef] = i
		}
		if len(refs) > 1 {
			result.Groups = append(result.Groups, classify(refs, preview.CandidatesTruncated))
		}
	}
	// Candidate graph components include every member of each existing group.
	// Assessing the whole component prevents an unkeyed bridge hiding a conflict.
	parent := make([]int, len(preview.Studies))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if parent[i] != i {
			parent[i] = find(parent[i])
		}
		return parent[i]
	}
	touched := map[int]bool{}
	for _, c := range preview.Candidates {
		a, okA := groupByRef[c.Left]
		b, okB := groupByRef[c.Right]
		if !okA || !okB {
			return nil, ErrUnavailable
		}
		touched[a] = true
		touched[b] = true
		ra, rb := find(a), find(b)
		if ra != rb {
			parent[rb] = ra
		}
	}
	components := map[int][]string{}
	componentConflict := map[int]bool{}
	for _, c := range preview.Candidates {
		if len(c.Conflicts) > 0 {
			componentConflict[find(groupByRef[c.Left])] = true
		}
	}
	for i, study := range preview.Studies {
		if !touched[i] {
			continue
		}
		root := find(i)
		for _, r := range study.Records {
			components[root] = append(components[root], r.OccurrenceRef)
		}
	}
	keys := make([]int, 0, len(components))
	for k := range components {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		entry := classify(components[k], preview.CandidatesTruncated)
		if componentConflict[k] {
			entry.Disposition = DuplicateIndividualReview
			entry.Reason = "candidate identifier conflicts require individual review"
		}
		result.CandidateComponents = append(result.CandidateComponents, entry)
	}
	// A conflict or uncertainty in a connected candidate component also
	// prevents automatic eligibility for a proposed group inside it.
	componentByRef := map[string]DuplicateReviewGroup{}
	for _, component := range result.CandidateComponents {
		for _, ref := range component.Members {
			componentByRef[ref] = component
		}
	}
	for i, group := range result.Groups {
		for _, ref := range group.Members {
			if component, ok := componentByRef[ref]; ok && component.Disposition == DuplicateIndividualReview {
				result.Groups[i].Disposition = DuplicateIndividualReview
				result.Groups[i].Reason = "connected candidate set requires individual review: " + component.Reason
				break
			}
		}
	}
	return result, nil
}
