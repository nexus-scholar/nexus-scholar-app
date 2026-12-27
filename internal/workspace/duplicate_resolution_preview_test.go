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
