package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// PersonalEvidence contains a document locator and an actor-private note.
type PersonalEvidence struct {
	ID      string          `json:"id"`
	Path    string          `json:"path"`
	Locator json.RawMessage `json:"locator"`
	Note    string          `json:"note"`
}

// SavePersonalEvidence is called only after the document adapter validates
// the source and produces a locator for the selected region.
func (s *Store) SavePersonalEvidence(ctx context.Context, actor, path string, locator json.RawMessage, note string) (PersonalEvidence, error) {
	if actor == "" || strings.TrimSpace(path) == "" || !json.Valid(locator) || string(locator) == "null" {
		return PersonalEvidence{}, errors.New("actor, source and valid locator required")
	}
	id, err := newID("PE-")
	if err != nil {
		return PersonalEvidence{}, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO personal_evidence(id, actor, path, locator, note) VALUES(?,?,?,?,?)`, id, actor, path, []byte(locator), note)
	if err != nil {
		return PersonalEvidence{}, err
	}
	return PersonalEvidence{ID: id, Path: path, Locator: locator, Note: note}, nil
}

func (s *Store) PersonalEvidence(ctx context.Context, actor, id string) (PersonalEvidence, error) {
	if actor == "" {
		return PersonalEvidence{}, ErrNotFound
	}
	var err error
	var e PersonalEvidence
	err = s.db.QueryRowContext(ctx, `SELECT id,path,locator,note FROM personal_evidence WHERE id=? AND actor=?`, id, actor).Scan(&e.ID, &e.Path, &e.Locator, &e.Note)
	if errors.Is(err, sql.ErrNoRows) {
		return PersonalEvidence{}, ErrNotFound
	}
	return e, err
}

func (s *Store) ListPersonalEvidence(ctx context.Context, actor string) ([]PersonalEvidence, error) {
	if actor == "" {
		return nil, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,path,locator,note FROM personal_evidence WHERE actor=? ORDER BY rowid DESC`, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []PersonalEvidence{}
	for rows.Next() {
		var e PersonalEvidence
		if err := rows.Scan(&e.ID, &e.Path, &e.Locator, &e.Note); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}
func (s *Store) RelocatePersonalEvidence(ctx context.Context, actor, id, path string) error {
	result, err := s.db.ExecContext(ctx, `UPDATE personal_evidence SET path=? WHERE actor=? AND id=?`, path, actor, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	return nil
}
