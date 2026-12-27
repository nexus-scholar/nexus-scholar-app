package researchworkspaces

import (
	"testing"

	"app/internal/workspace"
)

func TestDuplicateBatchJSONStrict(t *testing.T) {
	tests := []struct {
		name, body string
		valid      bool
	}{
		{"valid", `{"preview_digest":"sha256:x","decisions":[{"members":["a","b"],"representative":"a","field_sources":{"title":"a"}}],"rationale":"Reviewed"}`, true},
		{"duplicate top level", `{"preview_digest":"x","preview_digest":"y"}`, false},
		{"duplicate selection field", `{"decisions":[{"representative":"a","representative":"b"}]}`, false},
		{"duplicate nested source", `{"decisions":[{"field_sources":{"title":"a","title":"b"}}]}`, false},
		{"unknown top level", `{"unexpected":1}`, false},
		{"unknown selection field", `{"decisions":[{"unexpected":1}]}`, false},
		{"null root", `null`, false},
		{"null array", `{"decisions":null}`, false},
		{"null member", `{"decisions":[{"members":[null]}]}`, false},
		{"null source", `{"decisions":[{"field_sources":{"title":null}}]}`, false},
		{"trailing value", `{} {}`, false},
		{"truncated", `{"decisions":[`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var input workspace.DuplicateBatchInput
			err := duplicateBatchJSON([]byte(tt.body), &input)
			if (err == nil) != tt.valid {
				t.Fatalf("valid=%v, error=%v", tt.valid, err)
			}
		})
	}
}
