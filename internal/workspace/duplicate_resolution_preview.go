package workspace

import (
	"encoding/json"
	"sort"
)

type DecisionPreviewGroup struct {
	Members        []string          `json:"members"`
	DecisionID     string            `json:"decision_id,omitempty"`
	Representative string            `json:"representative,omitempty"`
	FieldSources   map[string]string `json:"field_sources,omitempty"`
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
	if len(history) == 0 {
		return base
	}
	ids := make([]string, 0, len(history))
	for _, event := range history {
		ids = append(ids, event.ID)
	}
	raw, _ := json.Marshal(struct {
		Base      string   `json:"base"`
		Decisions []string `json:"decisions"`
	}{base, ids})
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
