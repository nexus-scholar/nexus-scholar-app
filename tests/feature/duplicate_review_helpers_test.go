package feature_test

import (
	"app/internal/workspace"
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"
)

// reviewUnsafeGroups records the explicit synthetic decisions required before
// accepting legacy journey fixtures with incomplete or conflicting metadata.
func reviewUnsafeGroups(t *testing.T, store *workspace.Store, actor, workspaceID, reviewID string) workspace.CorpusPreview {
	t.Helper()
	ctx := context.Background()
	for index := 0; ; index++ {
		preview, err := store.PreviewCorpus(ctx, actor, workspaceID, reviewID)
		if err != nil {
			t.Fatal(err)
		}
		var members []string
		for _, conflict := range preview.DecisionResolution.Conflicts {
			if conflict.Reason == "proposed group requires individual review" {
				members = conflict.Members
				break
			}
		}
		if len(members) == 0 {
			return preview
		}
		var chosen *workspace.CorpusStudy
		for _, study := range preview.Studies {
			refs := []string{}
			for _, record := range study.Records {
				refs = append(refs, record.OccurrenceRef)
			}
			sort.Strings(refs)
			if reflect.DeepEqual(refs, members) {
				copy := study
				chosen = &copy
				break
			}
		}
		if chosen == nil {
			t.Fatalf("no proposed study for %v", members)
		}
		representative := ""
		for _, record := range chosen.Records {
			if record.ID == chosen.RepresentativeRecordID {
				representative = record.OccurrenceRef
				break
			}
		}
		fields := map[string]string{}
		if chosen.AbstractFrom != "" {
			fields["abstract"] = chosen.AbstractFrom
		}
		_, err = store.RecordDuplicateDecision(ctx, actor, workspaceID, reviewID, fmt.Sprintf("fixture-review-%d", index), workspace.DuplicateDecisionInput{PreviewDigest: preview.PreviewDigest, Members: members, Action: "confirm", Representative: representative, FieldSources: fields, Rationale: "Synthetic fixture manually reviewed"})
		if err != nil {
			t.Fatal(err)
		}
	}
}
