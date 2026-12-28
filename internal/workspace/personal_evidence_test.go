package workspace

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestPersonalEvidencePersistsAndIsActorScoped(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.SavePersonalEvidence(t.Context(), "actor-a", "example.pdf", json.RawMessage(`{"page":2}`), "private")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PersonalEvidence(t.Context(), "actor-b", saved.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other actor: %v", err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.PersonalEvidence(t.Context(), "actor-a", saved.ID)
	if err != nil || got.Note != "private" || string(got.Locator) != `{"page":2}` {
		t.Fatalf("reopen: %+v %v", got, err)
	}
}
