package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"sort"
)

type DecisionPreviewGroup struct {
	Resolved       *ResolvedStudyFields `json:"resolved,omitempty"`
	Members        []string             `json:"members"`
	DecisionID     string               `json:"decision_id,omitempty"`
	Representative string               `json:"representative,omitempty"`
	FieldSources   map[string]string    `json:"field_sources,omitempty"`
}
type DecisionPreviewConflict struct {
	DecisionIDs []string `json:"decision_ids"`
	Members     []string `json:"members"`
	Reason      string   `json:"reason"`
}
type DecisionPreviewDecision struct {
	ID          string `json:"id"`
	HeadID      string `json:"head_id"`
	Actor       string `json:"actor"`
	Timestamp   string `json:"timestamp"`
	RuleVersion string `json:"rule_version"`
	DuplicateDecisionInput
}
type DecisionPreviewHead struct {
	Members []string `json:"members"`
	HeadID  string   `json:"head_id"`
}
type DecisionResolutionPreview struct {
	Heads     []DecisionPreviewHead     `json:"heads"`
	Groups    []DecisionPreviewGroup    `json:"groups"`
	Conflicts []DecisionPreviewConflict `json:"conflicts"`
	Decisions []DecisionPreviewDecision `json:"decisions"`
}

func decisionBoundDigest(base string, history []DuplicateDecision) string {
	ids := make([]string, 0, len(history))
	for _, event := range history {
		ids = append(ids, event.ID)
	}
	raw, _ := json.Marshal(struct {
		Version   string   `json:"version"`
		Policy    string   `json:"policy"`
		Base      string   `json:"base"`
		Decisions []string `json:"decisions"`
	}{resolvedCorpusVersion, duplicatePolicyVersion, base, ids})
	return "sha256:" + digest(raw)
}

func projectDuplicateDecisions(studies []CorpusStudy, history []DuplicateDecision) (DecisionResolutionPreview, error) {
	result := DecisionResolutionPreview{Groups: []DecisionPreviewGroup{}, Conflicts: []DecisionPreviewConflict{}, Decisions: []DecisionPreviewDecision{}, Heads: []DecisionPreviewHead{}}
	states, err := duplicateDecisionStates(history)
	if err != nil {
		return result, err
	}
	keys := make([]string, 0, len(states))
	for key := range states {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		var members []string
		if json.Unmarshal([]byte(key), &members) != nil {
			return result, ErrUnavailable
		}
		result.Heads = append(result.Heads, DecisionPreviewHead{Members: members, HeadID: states[key].Head})
	}
	selected := map[string]string{}
	for _, state := range states {
		if len(state.Active) > 0 {
			selected[state.Active[len(state.Active)-1].ID] = state.Head
		}
	}
	for _, event := range history {
		if selected[event.ID] != "" {
			result.Decisions = append(result.Decisions, DecisionPreviewDecision{ID: event.ID, HeadID: selected[event.ID], Actor: event.Actor, Timestamp: event.Timestamp, RuleVersion: event.RuleVersion, DuplicateDecisionInput: event.DuplicateDecisionInput})
		}
	}
	base := make([][]string, 0, len(studies))
	membership := map[string]int{}
	for _, study := range studies {
		refs := make([]string, 0, len(study.Records))
		for _, record := range study.Records {
			if record.OccurrenceRef == "" {
				return result, ErrUnavailable
			}
			if _, ok := membership[record.OccurrenceRef]; ok {
				return result, ErrUnavailable
			}
			membership[record.OccurrenceRef] = len(base)
			refs = append(refs, record.OccurrenceRef)
		}
		if len(refs) == 0 {
			return result, ErrUnavailable
		}
		sort.Strings(refs)
		base = append(base, refs)
	}
	invalid := map[string]bool{}
	owners := map[string][]string{}
	for _, decision := range result.Decisions {
		for _, ref := range decision.Members {
			owners[ref] = append(owners[ref], decision.ID)
		}
	}
	refs := make([]string, 0, len(owners))
	for ref := range owners {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	overlaps := map[string]*DecisionPreviewConflict{}
	for _, ref := range refs {
		ids := owners[ref]
		if len(ids) > 1 {
			invalidIDs := append([]string(nil), ids...)
			sort.Strings(invalidIDs)
			raw, _ := json.Marshal(invalidIDs)
			key := string(raw)
			if overlaps[key] == nil {
				overlaps[key] = &DecisionPreviewConflict{DecisionIDs: invalidIDs, Members: []string{}, Reason: "overlapping decisions require individual review"}
			}
			overlaps[key].Members = append(overlaps[key].Members, ref)
			for _, id := range ids {
				invalid[id] = true
			}
		}
	}
	overlapKeys := make([]string, 0, len(overlaps))
	for key := range overlaps {
		overlapKeys = append(overlapKeys, key)
	}
	sort.Strings(overlapKeys)
	for _, key := range overlapKeys {
		result.Conflicts = append(result.Conflicts, *overlaps[key])
	}
	for _, decision := range result.Decisions {
		touched := map[int]int{}
		missing := false
		for _, ref := range decision.Members {
			index, ok := membership[ref]
			if !ok {
				missing = true
			} else {
				touched[index]++
			}
		}
		partial := false
		for index, count := range touched {
			if count != len(base[index]) {
				partial = true
			}
		}
		if missing || partial {
			invalid[decision.ID] = true
			result.Conflicts = append(result.Conflicts, DecisionPreviewConflict{DecisionIDs: []string{decision.ID}, Members: append([]string(nil), decision.Members...), Reason: "decision no longer covers complete proposed groups"})
		}
	}
	consumed := map[int]bool{}
	for _, decision := range result.Decisions {
		if invalid[decision.ID] {
			continue
		}
		for _, ref := range decision.Members {
			consumed[membership[ref]] = true
		}
		if decision.Action == "keep_separate" {
			for _, ref := range decision.Members {
				result.Groups = append(result.Groups, DecisionPreviewGroup{Members: []string{ref}, DecisionID: decision.ID})
			}
		} else {
			result.Groups = append(result.Groups, DecisionPreviewGroup{Members: append([]string(nil), decision.Members...), DecisionID: decision.ID, Representative: decision.Representative, FieldSources: decision.FieldSources})
		}
	}
	for i, refs := range base {
		if !consumed[i] {
			result.Groups = append(result.Groups, DecisionPreviewGroup{Members: refs})
		}
	}
	sort.Slice(result.Groups, func(i, j int) bool { return result.Groups[i].Members[0] < result.Groups[j].Members[0] })
	return result, nil
}

// Existing Corpus groups are proposals. An unsafe multi-record group must
// have an explicit decision even when another group has been reviewed.
func addUnreviewedGroupConflicts(projection *DecisionResolutionPreview, assessment *DuplicateReviewPreview) {
	covered := map[string]bool{}
	for _, decision := range projection.Decisions {
		for _, ref := range decision.Members {
			covered[ref] = true
		}
	}
	for _, group := range assessment.Groups {
		if len(group.Members) < 2 || group.Disposition != DuplicateIndividualReview {
			continue
		}
		reviewed := true
		for _, ref := range group.Members {
			if !covered[ref] {
				reviewed = false
				break
			}
		}
		if !reviewed {
			projection.Conflicts = append(projection.Conflicts, DecisionPreviewConflict{DecisionIDs: []string{}, Members: append([]string(nil), group.Members...), Reason: "proposed group requires individual review"})
		}
	}
}

func sameDuplicateGroupEvidence(left, right DuplicateReviewGroup) bool {
	left.ConnectedComponent = nil
	right.ConnectedComponent = nil
	if left.AuthorConflicts == nil {
		left.AuthorConflicts = []DuplicateAuthorEvidence{}
	}
	if right.AuthorConflicts == nil {
		right.AuthorConflicts = []DuplicateAuthorEvidence{}
	}
	if left.IdentifierConflicts == nil {
		left.IdentifierConflicts = []DuplicateIdentifierConflict{}
	}
	if right.IdentifierConflicts == nil {
		right.IdentifierConflicts = []DuplicateIdentifierConflict{}
	}
	if left.Notes == nil {
		left.Notes = []string{}
	}
	if right.Notes == nil {
		right.Notes = []string{}
	}
	if left.Reasons == nil {
		left.Reasons = []string{}
	}
	if right.Reasons == nil {
		right.Reasons = []string{}
	}
	return reflect.DeepEqual(left, right)
}

func addChangedEvidenceConflicts(projection *DecisionResolutionPreview, assessment *DuplicateReviewPreview, history []DuplicateDecision, protocol string, matching CorpusMatching, laterSources map[string]bool) {
	if len(projection.Decisions) == 0 {
		return
	}
	events := map[string]DuplicateDecision{}
	for _, event := range history {
		events[event.ID] = event
	}
	candidates := append(append([]DuplicateReviewGroup{}, assessment.Groups...), assessment.CandidateComponents...)
	byMembers := map[string]*DuplicateReviewGroup{}
	for i := range candidates {
		raw, _ := json.Marshal(candidates[i].Members)
		key := string(raw)
		if byMembers[key] == nil {
			byMembers[key] = &candidates[i]
		}
	}
	blocked := map[string]bool{}
	for _, conflict := range projection.Conflicts {
		for _, id := range conflict.DecisionIDs {
			blocked[id] = true
		}
	}
	candidateIndex := indexDuplicateCandidates(matching.Candidates)
	occurrences := make(map[string]DuplicateOccurrenceEvidence, len(assessment.Occurrences))
	duplicateRefs := map[string]bool{}
	for _, item := range assessment.Occurrences {
		if _, exists := occurrences[item.Ref]; exists {
			duplicateRefs[item.Ref] = true
		}
		occurrences[item.Ref] = item
	}
	for _, active := range projection.Decisions {
		if blocked[active.ID] {
			continue
		}
		event, ok := events[active.ID]
		if !ok {
			projection.Conflicts = append(projection.Conflicts, DecisionPreviewConflict{DecisionIDs: []string{active.ID}, Members: active.Members, Reason: "decision evidence is unavailable"})
			continue
		}
		key, _ := json.Marshal(active.Members)
		current := byMembers[string(key)]
		changed := current == nil || event.RuleVersion != assessment.RuleVersion || event.ParserVersion != corpusParserVersion || event.ProtocolFingerprint != protocol || laterSources[event.ID]
		if !changed {
			relevant := map[string]bool{}
			for _, ref := range event.Members {
				relevant[ref] = true
			}
			if event.Connected != nil {
				for _, ref := range event.Connected.Members {
					relevant[ref] = true
				}
			}
			seen := map[string]bool{}
			for _, source := range event.Sources {
				item, exists := occurrences[source.Ref]
				if !relevant[source.Ref] || seen[source.Ref] || !exists || duplicateRefs[source.Ref] || source.SourceID == "" || source.SourceFormat == "" || source.Position < 1 || source.SourceSHA256 == "" || source.SourceSHA256 != item.SourceSHA256 || source.SourceID != item.SourceID || source.SourceName != item.SourceName || source.SourceFormat != item.SourceFormat || source.Position != item.Position {
					changed = true
					break
				}
				if item.Discovery == nil {
					changed = source.DiscoveryRunID != "" || source.DiscoveryOrdinal != nil
				} else {
					changed = source.DiscoveryRunID != item.Discovery.RunID || source.DiscoveryOrdinal == nil || *source.DiscoveryOrdinal != item.Discovery.Ordinal
				}
				if changed {
					break
				}
				seen[source.Ref] = true
			}
			if len(seen) != len(relevant) {
				changed = true
			}
		}
		if !changed && event.CandidateDigest != "" {
			refs := append([]string(nil), event.Members...)
			if event.Connected != nil {
				refs = append(refs, event.Connected.Members...)
			}
			changed = event.CandidateDigest != duplicateCandidateDigestIndexed(matching, refs, candidateIndex)
		}
		if !changed {
			changed = !sameDuplicateGroupEvidence(event.Group, *current)
			if !changed && current.ConnectedComponent != nil {
				index := *current.ConnectedComponent
				changed = event.Connected == nil || index < 0 || index >= len(assessment.CandidateComponents)
				if !changed {
					changed = !sameDuplicateGroupEvidence(*event.Connected, assessment.CandidateComponents[index])
				}
			} else if !changed && event.Connected != nil {
				changed = true
			}
		}
		if changed {
			projection.Conflicts = append(projection.Conflicts, DecisionPreviewConflict{DecisionIDs: []string{active.ID}, Members: append([]string(nil), active.Members...), Reason: "decision evidence changed; review this group again"})
		}
	}
}

func indexDuplicateCandidates(candidates []CorpusCandidate) map[string][]int {
	index := map[string][]int{}
	for i, candidate := range candidates {
		index[candidate.Left] = append(index[candidate.Left], i)
		if candidate.Right != candidate.Left {
			index[candidate.Right] = append(index[candidate.Right], i)
		}
	}
	return index
}
func duplicateCandidateDigest(matching CorpusMatching, members []string) string {
	return duplicateCandidateDigestIndexed(matching, members, indexDuplicateCandidates(matching.Candidates))
}
func duplicateCandidateDigestIndexed(matching CorpusMatching, members []string, index map[string][]int) string {
	refs := map[string]bool{}
	for _, ref := range members {
		refs[ref] = true
	}
	keys := make([]string, 0, len(refs))
	for ref := range refs {
		keys = append(keys, ref)
	}
	sort.Strings(keys)
	seen := map[int]bool{}
	indices := []int{}
	for _, ref := range keys {
		for _, i := range index[ref] {
			if !seen[i] {
				seen[i] = true
				indices = append(indices, i)
			}
		}
	}
	sort.Ints(indices)
	candidates := make([]CorpusCandidate, 0, len(indices))
	for _, i := range indices {
		candidates = append(candidates, matching.Candidates[i])
	}
	raw, _ := json.Marshal(struct {
		Version    string            `json:"version"`
		Parser     string            `json:"parser"`
		Profile    string            `json:"profile"`
		Limit      int               `json:"limit"`
		Truncated  bool              `json:"truncated"`
		Members    []string          `json:"members"`
		Candidates []CorpusCandidate `json:"candidates"`
	}{"nexus-candidate-evidence-v1", matching.ParserVersion, matching.MatchProfile, matching.MaxCandidates, matching.CandidatesTruncated, keys, candidates})
	return "sha256:" + digest(raw)
}

// Older decisions did not record their candidate evidence. A later staged
// source makes that evidence unverifiable, so require a fresh decision.
func decisionsWithLaterSources(ctx context.Context, tx *sql.Tx, reviewID string, projection DecisionResolutionPreview, history []DuplicateDecision, matching CorpusMatching) (map[string]bool, error) {
	result := map[string]bool{}
	events := map[string]DuplicateDecision{}
	for _, event := range history {
		events[event.ID] = event
	}
	needed := false
	for _, active := range projection.Decisions {
		event, ok := events[active.ID]
		if !ok {
			return nil, ErrUnavailable
		}
		if event.CandidateDigest == "" || matching.CandidatesTruncated {
			needed = true
		}
	}
	if !needed {
		return result, nil
	}
	var lastStage int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence),0) FROM audit_events WHERE encoding='contract-v1' AND json_extract(CAST(envelope AS TEXT),'$.action')='corpus_stage' AND json_extract(CAST(envelope AS TEXT),'$.payload.review_id')=?`, reviewID).Scan(&lastStage); err != nil {
		return nil, err
	}
	sequences := map[string]int64{}
	rows, err := tx.QueryContext(ctx, `SELECT sequence,json_extract(CAST(envelope AS TEXT),'$.object_id') FROM audit_events WHERE encoding='contract-v1' AND json_extract(CAST(envelope AS TEXT),'$.action')='duplicate_decision' AND json_extract(CAST(envelope AS TEXT),'$.payload.review_id')=?`, reviewID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var seq int64
		var id string
		if err = rows.Scan(&seq, &id); err != nil {
			rows.Close()
			return nil, err
		}
		if _, exists := sequences[id]; exists {
			rows.Close()
			return nil, ErrUnavailable
		}
		sequences[id] = seq
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, active := range projection.Decisions {
		event := events[active.ID]
		if event.CandidateDigest != "" && !matching.CandidatesTruncated {
			continue
		}
		seq, ok := sequences[event.ID]
		if !ok {
			return nil, ErrUnavailable
		}
		result[event.ID] = lastStage > seq
	}
	return result, nil
}
