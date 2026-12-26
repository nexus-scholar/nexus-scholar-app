package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/nexus-scholar/scholar-corpus/corpus"
	"github.com/nexus-scholar/scholar-discovery/discovery"
)

// Ordinal is zero-based within the run. Corpus positions are one-based
// within each import, including repeated imports of the same run.
type DiscoveryOccurrence struct {
	RunID   string           `json:"run_id"`
	Ordinal int              `json:"ordinal"`
	Record  discovery.Record `json:"record"`
}

func (s *Store) StageDiscoveryRun(ctx context.Context, actor, workspaceID, reviewID, runID, key, label string) (CorpusSource, error) {
	if strings.TrimSpace(runID) == "" {
		return CorpusSource{}, ErrNotFound
	}
	if strings.TrimSpace(label) == "" {
		label = "Discovery run " + runID
	}
	return s.stageSource(ctx, actor, workspaceID, reviewID, key, label, "discovery-"+runID+".json", nil, runID)
}

func discoveryOccurrences(ctx context.Context, tx *sql.Tx, reviewID, runID string) ([]DiscoveryOccurrence, error) {
	fingerprint, _, err := corpusReviewConfirmed(ctx, tx, reviewID)
	if err != nil {
		return nil, err
	}
	run, err := readDiscoveryRun(ctx, tx, runID, false)
	if err != nil {
		return nil, err
	}
	if run.Scope.Kind != "review" || run.Scope.ID != reviewID || run.ScopeDigest != fingerprint {
		return nil, ErrCorpusDiscoveryScope
	}
	if run.Status != discovery.RunSucceeded && run.Status != discovery.RunPartial {
		return nil, ErrCorpusDiscoveryNotReady
	}
	records, err := loadDiscoveryRecords(ctx, tx, runID)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, ErrCorpusDiscoveryEmpty
	}
	var storedDigest string
	if err = tx.QueryRowContext(ctx, `SELECT data_digest FROM discovery_runs WHERE id=?`, runID).Scan(&storedDigest); err != nil {
		return nil, err
	}
	if storedDigest == "" || len(records) != run.RecordCount || discoveryDataDigest(run.Legs, records) != storedDigest {
		return nil, ErrUnavailable
	}

	items := make([]DiscoveryOccurrence, len(records))
	for i, record := range records {
		items[i] = DiscoveryOccurrence{RunID: runID, Ordinal: i, Record: record}
	}
	return items, nil
}

func loadDiscoveryRecords(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, runID string) ([]discovery.Record, error) {
	rows, err := q.QueryContext(ctx, `SELECT ordinal,record FROM discovery_records WHERE run_id=? ORDER BY ordinal`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []discovery.Record{}
	for rows.Next() {
		var raw []byte
		var ordinal int
		if err = rows.Scan(&ordinal, &raw); err != nil {
			return nil, err
		}
		var record discovery.Record
		if ordinal != len(records) || json.Unmarshal(raw, &record) != nil {
			return nil, ErrUnavailable
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

// Provider keys (including synthetic fingerprints) and duplicate hints
// are provenance only. Only bibliographic identifiers enter Corpus.
func discoveryInput(item DiscoveryOccurrence) corpus.Record {
	r := item.Record
	input := corpus.Record{Position: item.Ordinal + 1, Title: r.Title, Authors: r.Authors, Year: r.Year, Abstract: r.Abstract}
	if r.DOI != "" {
		input.Identifiers = append(input.Identifiers, corpus.Identifier{Kind: corpus.IdentifierDOI, Value: r.DOI})
	}
	if r.Provider == "pubmed" && r.ProviderID != "" && strings.Trim(r.ProviderID, "0123456789") == "" {
		input.Identifiers = append(input.Identifiers, corpus.Identifier{Kind: corpus.IdentifierPMID, Value: r.ProviderID})
	}
	if r.Type != "" {
		input.PublicationTypes = []string{r.Type}
	}
	return input
}

// Read the immutable source once per import. A normalized run record never
// depends on a live provider or on a later read of the discovery run.
type frozenDiscovery map[string][]DiscoveryOccurrence

func frozenDiscoverySources(ctx context.Context, tx *sql.Tx, reviewID string) (frozenDiscovery, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,discovery_run_id,original_bytes,sha256 FROM corpus_sources WHERE review_id=? AND format='discovery'`, reviewID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := frozenDiscovery{}
	for rows.Next() {
		var id, runID, sha string
		var raw []byte
		if err := rows.Scan(&id, &runID, &raw, &sha); err != nil {
			return nil, err
		}
		var items []DiscoveryOccurrence
		if runID == "" || digest(raw) != sha || json.Unmarshal(raw, &items) != nil || len(items) == 0 {
			return nil, ErrUnavailable
		}
		for i, item := range items {
			if item.RunID != runID || item.Ordinal != i {
				return nil, ErrUnavailable
			}
		}
		sources[id] = items
	}
	return sources, rows.Err()
}

func (sources frozenDiscovery) bind(r *CorpusRecord) error {
	items, ok := sources[r.SourceID]
	if !ok {
		return nil
	}
	if r.Position < 1 || r.Position > len(items) {
		return ErrUnavailable
	}
	r.Discovery = &items[r.Position-1]
	return nil
}
