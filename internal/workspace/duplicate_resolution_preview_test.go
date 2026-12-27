package workspace

import "testing"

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
