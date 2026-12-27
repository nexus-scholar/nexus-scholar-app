package workspace

import (
	"github.com/nexus-scholar/scholar-corpus/corpus"
	"testing"
)

func TestDecisionPreviewConflictsAndUndo(t *testing.T) {
	studies := []CorpusStudy{{Records: []CorpusRecord{{OccurrenceRef: "a"}, {OccurrenceRef: "b"}}}, {Records: []CorpusRecord{{OccurrenceRef: "c"}}}}
	first := DuplicateDecision{ID: "first", DuplicateDecisionInput: DuplicateDecisionInput{Members: []string{"a", "b"}, Action: "keep_separate"}}
	other := DuplicateDecision{ID: "other", DuplicateDecisionInput: DuplicateDecisionInput{Members: []string{"b", "c"}, Action: "confirm", Representative: "b"}}
	preview, err := projectDuplicateDecisions(studies, []DuplicateDecision{first})
	if err != nil || len(preview.Groups) != 3 || len(preview.Conflicts) != 0 {
		t.Fatalf("distinct preview: %+v %v", preview, err)
	}
	preview, err = projectDuplicateDecisions(studies, []DuplicateDecision{first, other})
	if err != nil || len(preview.Conflicts) < 1 || len(preview.Groups) != 2 {
		t.Fatalf("overlap must remain unresolved: %+v %v", preview, err)
	}
	undo := DuplicateDecision{ID: "undo", UndoDecisionID: "first", DuplicateDecisionInput: DuplicateDecisionInput{Members: []string{"a", "b"}, Action: "undo", SupersedesID: "first"}}
	preview, err = projectDuplicateDecisions(studies, []DuplicateDecision{first, other, undo})
	if err != nil || len(preview.Conflicts) == 0 {
		t.Fatalf("partial base group must remain unresolved: %+v %v", preview, err)
	}
}

func TestDuplicateAvailableFieldsReflectValidSourceValues(t *testing.T) {
	parsed, err := corpus.Parse("synthetic.ris", []byte("TY  - JOUR\nTI  - A title\nAU  - Lee\nPY  - 2024\nJO  - Journal A\nER  -\nTY  - JOUR\nTI  - A title\nJO  - Journal A\nJO  - Journal B\nER  -\n"))
	if err != nil {
		t.Fatal(err)
	}
	first := duplicateAvailableFields(DuplicateOccurrenceEvidence{Record: parsed.Records[0]})
	if first["venue"] != "Journal A" || first["title"] != "A title" || first["year"] != "2024" || first["publication_type"] != "JOUR" {
		t.Fatalf("available values: %#v", first)
	}
	second := duplicateAvailableFields(DuplicateOccurrenceEvidence{Record: parsed.Records[1]})
	if _, ok := second["venue"]; ok {
		t.Fatalf("conflicting venue offered: %#v", second)
	}
	if _, ok := second["authors"]; ok {
		t.Fatalf("missing author offered: %#v", second)
	}
}

func TestDecisionPreviewRejectsChangedPolicyVersion(t *testing.T) {
	group := DuplicateReviewGroup{Members: []string{"a", "b"}, Disposition: DuplicateIndividualReview, Reason: "review"}
	event := DuplicateDecision{ID: "decision", ProtocolFingerprint: "sha256:protocol", ParserVersion: corpusParserVersion, RuleVersion: "old-policy", Group: group, DuplicateDecisionInput: DuplicateDecisionInput{Members: group.Members, Action: "keep_separate"}}
	preview, err := projectDuplicateDecisions([]CorpusStudy{{Records: []CorpusRecord{{OccurrenceRef: "a"}, {OccurrenceRef: "b"}}}}, []DuplicateDecision{event})
	if err != nil {
		t.Fatal(err)
	}
	assessment := DuplicateReviewPreview{RuleVersion: duplicatePolicyVersion, Groups: []DuplicateReviewGroup{group}}
	addChangedEvidenceConflicts(&preview, &assessment, []DuplicateDecision{event}, "sha256:protocol", CorpusMatching{}, nil)
	if len(preview.Conflicts) != 1 {
		t.Fatalf("policy change not blocked: %+v", preview)
	}
}

func TestDecisionPreviewRejectsChangedCandidateEvidence(t *testing.T) {
	group := DuplicateReviewGroup{Members: []string{"a", "b"}, Disposition: DuplicateIndividualReview, Reason: "review"}
	matching := CorpusMatching{ParserVersion: corpusParserVersion, MatchProfile: "corpus-match-v1", MaxCandidates: 10000, Candidates: []CorpusCandidate{{Left: "a", Right: "b", Evidence: []CorpusEvidence{{Rule: "pmid", Identifier: "1"}}}}}
	event := DuplicateDecision{ID: "decision", ProtocolFingerprint: "sha256:protocol", ParserVersion: corpusParserVersion, RuleVersion: duplicatePolicyVersion, Group: group, DuplicateDecisionInput: DuplicateDecisionInput{Members: group.Members, Action: "confirm", Representative: "a"}}
	event.CandidateDigest = duplicateCandidateDigest(matching, group.Members)
	preview, err := projectDuplicateDecisions([]CorpusStudy{{Records: []CorpusRecord{{OccurrenceRef: "a"}, {OccurrenceRef: "b"}}}}, []DuplicateDecision{event})
	if err != nil {
		t.Fatal(err)
	}
	matching.Candidates[0].Evidence[0].Identifier = "2"
	assessment := DuplicateReviewPreview{RuleVersion: duplicatePolicyVersion, Groups: []DuplicateReviewGroup{group}}
	addChangedEvidenceConflicts(&preview, &assessment, []DuplicateDecision{event}, "sha256:protocol", matching, nil)
	if len(preview.Conflicts) != 1 {
		t.Fatalf("changed pair evidence not blocked: %+v", preview)
	}
	matching.Candidates[0].Evidence[0].Identifier = "1"
	preview, err = projectDuplicateDecisions([]CorpusStudy{{Records: []CorpusRecord{{OccurrenceRef: "a"}, {OccurrenceRef: "b"}}}}, []DuplicateDecision{event})
	if err != nil {
		t.Fatal(err)
	}
	addChangedEvidenceConflicts(&preview, &assessment, []DuplicateDecision{event}, "sha256:protocol", matching, map[string]bool{event.ID: true})
	if len(preview.Conflicts) != 1 {
		t.Fatalf("later source with incomplete evidence not blocked: %+v", preview)
	}
}

func TestDecisionPreviewChecksAllConnectedSourceIdentities(t *testing.T) {
	index := 0
	group := DuplicateReviewGroup{Members: []string{"a", "b"}, Reason: "review", ConnectedComponent: &index}
	connected := DuplicateReviewGroup{Members: []string{"a", "b", "c"}, Reason: "connected"}
	assessment := DuplicateReviewPreview{RuleVersion: duplicatePolicyVersion, Groups: []DuplicateReviewGroup{group}, CandidateComponents: []DuplicateReviewGroup{connected}}
	event := DuplicateDecision{ID: "decision", ProtocolFingerprint: "protocol", ParserVersion: corpusParserVersion, RuleVersion: duplicatePolicyVersion, Group: group, Connected: &connected, DuplicateDecisionInput: DuplicateDecisionInput{Members: group.Members}}
	for i, ref := range []string{"a", "b", "c"} {
		assessment.Occurrences = append(assessment.Occurrences, DuplicateOccurrenceEvidence{Ref: ref, SourceID: ref, SourceName: "synthetic.ris", SourceSHA256: "original", SourceFormat: "ris", Position: i + 1})
		event.Sources = append(event.Sources, DuplicateDecisionSource{Ref: ref, SourceID: ref, SourceName: "synthetic.ris", SourceSHA256: "original", SourceFormat: "ris", Position: i + 1})
	}
	check := func() int {
		projection := DecisionResolutionPreview{Decisions: []DecisionPreviewDecision{{ID: event.ID, DuplicateDecisionInput: event.DuplicateDecisionInput}}}
		addChangedEvidenceConflicts(&projection, &assessment, []DuplicateDecision{event}, "protocol", CorpusMatching{}, nil)
		return len(projection.Conflicts)
	}
	if check() != 0 {
		t.Fatal("unchanged evidence blocked")
	}
	assessment.Occurrences[2].SourceSHA256 = "changed"
	if check() != 1 {
		t.Fatal("changed connected source digest accepted")
	}
	assessment.Occurrences[2].SourceSHA256 = "original"
	assessment.Occurrences[2].Position++
	if check() != 1 {
		t.Fatal("changed connected occurrence identity accepted")
	}
	assessment.Occurrences[2].Position--
	event.Sources = event.Sources[:2]
	if check() != 1 {
		t.Fatal("missing connected source evidence accepted")
	}
}
