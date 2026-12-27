package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type DuplicateDecisionInput struct {
	PreviewDigest  string            `json:"preview_digest"`
	Members        []string          `json:"members"`
	Action         string            `json:"action"`
	Representative string            `json:"representative,omitempty"`
	FieldSources   map[string]string `json:"field_sources,omitempty"`
	SupersedesID   string            `json:"supersedes_id,omitempty"`
	Rationale      string            `json:"rationale"`
}

type DuplicateDecision struct {
	CandidateDigest     string                         `json:"candidate_digest,omitempty"`
	PriorDecisionID     string                         `json:"prior_decision_id,omitempty"`
	PriorPreviewDigest  string                         `json:"prior_preview_digest,omitempty"`
	UndoDecisionID      string                         `json:"undo_decision_id,omitempty"`
	ProtocolFingerprint string                         `json:"protocol_fingerprint"`
	ParserVersion       string                         `json:"parser_version"`
	ID                  string                         `json:"id"`
	ReviewID            string                         `json:"review_id"`
	Actor               string                         `json:"actor"`
	Timestamp           string                         `json:"timestamp"`
	RuleVersion         string                         `json:"rule_version"`
	Group               DuplicateReviewGroup           `json:"group"`
	Sources             []DuplicateDecisionSource      `json:"sources"`
	SourceDiagnostics   []DuplicateDecisionDiagnostics `json:"source_diagnostics"`
	Connected           *DuplicateReviewGroup          `json:"connected_component,omitempty"`
	DuplicateDecisionInput
}

type DuplicateDecisionDiagnostics struct {
	SourceID string   `json:"source_id"`
	Count    int      `json:"count"`
	SHA256   string   `json:"sha256"`
	Codes    []string `json:"codes"`
}

type DuplicateDecisionSource struct {
	DiagnosticCount   int      `json:"diagnostic_count"`
	DiagnosticsSHA256 string   `json:"diagnostics_sha256,omitempty"`
	DiagnosticCodes   []string `json:"diagnostic_codes,omitempty"`
	SourceName        string   `json:"source_name"`
	Ref               string   `json:"ref"`
	SourceID          string   `json:"source_id"`
	SourceSHA256      string   `json:"source_sha256"`
	SourceFormat      string   `json:"source_format"`
	Position          int      `json:"position"`
	DiscoveryRunID    string   `json:"discovery_run_id,omitempty"`
	DiscoveryOrdinal  *int     `json:"discovery_ordinal,omitempty"`
}

// RecordDuplicateDecision records a researcher decision. It does not yet apply
// it to matching or acceptance. The audit chain is the append-only history.
func (s *Store) RecordDuplicateDecision(ctx context.Context, actor, workspaceID, reviewID, key string, input DuplicateDecisionInput) (DuplicateDecision, error) {
	if actor == "" || key == "" {
		return DuplicateDecision{}, &CorpusInvalid{Field: "idempotency_key", Message: "actor and idempotency key required"}
	}
	if len(input.Members) < 2 {
		return DuplicateDecision{}, &CorpusInvalid{Field: "members", Message: "provide at least two occurrence references"}
	}
	input.Members = append([]string(nil), input.Members...)
	sort.Strings(input.Members)
	for i, ref := range input.Members {
		if ref == "" || (i > 0 && ref == input.Members[i-1]) {
			return DuplicateDecision{}, &CorpusInvalid{Field: "members", Message: "references must be unique"}
		}
	}
	if len(input.FieldSources) == 0 {
		input.FieldSources = nil
	}
	input.Rationale = strings.TrimSpace(input.Rationale)
	if input.Rationale == "" || !utf8.ValidString(input.Rationale) || utf8.RuneCountInString(input.Rationale) > 1000 {
		return DuplicateDecision{}, &CorpusInvalid{Field: "rationale", Message: "provide a rationale of at most 1000 characters"}
	}
	if input.Action != "confirm" && input.Action != "keep_separate" && input.Action != "undo" {
		return DuplicateDecision{}, &CorpusInvalid{Field: "action", Message: "unsupported decision"}
	}
	if input.Action == "confirm" {
		if !containsString(input.Members, input.Representative) {
			return DuplicateDecision{}, &CorpusInvalid{Field: "representative", Message: "choose a member"}
		}
		for field, ref := range input.FieldSources {
			switch field {
			case "title", "authors", "year", "abstract", "venue", "publication_type":
			default:
				return DuplicateDecision{}, &CorpusInvalid{Field: "field_sources", Message: "unknown field"}
			}
			if !containsString(input.Members, ref) {
				return DuplicateDecision{}, &CorpusInvalid{Field: "field_sources", Message: "choose a member source"}
			}
		}
	} else if input.Representative != "" || len(input.FieldSources) > 0 {
		return DuplicateDecision{}, &CorpusInvalid{Field: "representative", Message: "only confirmations select fields"}
	}
	raw, err := json.Marshal(struct {
		ReviewID string                 `json:"review_id"`
		Input    DuplicateDecisionInput `json:"input"`
	}{reviewID, input})
	if err != nil {
		return DuplicateDecision{}, err
	}
	requestHash := digest(raw)
	db, err := s.draftDB(ctx, actor, workspaceID)
	if err != nil {
		return DuplicateDecision{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DuplicateDecision{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE drafts SET state=state WHERE 0`); err != nil {
		return DuplicateDecision{}, err
	}
	if err = s.checkAuditChain(ctx, tx, workspaceID); err != nil {
		return DuplicateDecision{}, err
	}
	var storedHash string
	var stored []byte
	err = tx.QueryRowContext(ctx, `SELECT request_hash,response FROM corpus_requests WHERE actor=? AND operation='duplicate_decision' AND request_key=?`, actor, key).Scan(&storedHash, &stored)
	if err == nil {
		if storedHash != requestHash {
			return DuplicateDecision{}, ErrConflict
		}
		var event DuplicateDecision
		decoder := json.NewDecoder(strings.NewReader(string(stored)))
		decoder.DisallowUnknownFields()
		if !json.Valid(stored) || decoder.Decode(&event) != nil || event.ID == "" || event.Actor != actor || event.ReviewID != reviewID || !reflect.DeepEqual(event.DuplicateDecisionInput, input) {
			return DuplicateDecision{}, ErrUnavailable
		}
		history, err := readDuplicateDecisions(ctx, tx, reviewID)
		if err != nil {
			return DuplicateDecision{}, err
		}
		var audited *DuplicateDecision
		for i := range history {
			if history[i].ID == event.ID {
				if audited != nil || !reflect.DeepEqual(history[i], event) {
					return DuplicateDecision{}, ErrUnavailable
				}
				audited = &history[i]
			}
		}
		if audited == nil {
			return DuplicateDecision{}, ErrUnavailable
		}
		return *audited, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return DuplicateDecision{}, err
	}
	protocol, _, err := corpusReviewConfirmed(ctx, tx, reviewID)
	if err != nil {
		return DuplicateDecision{}, err
	}
	var accepted int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM corpus_snapshots WHERE review_id=?`, reviewID).Scan(&accepted); err != nil {
		return DuplicateDecision{}, err
	}
	if accepted != 0 {
		return DuplicateDecision{}, ErrCorpusAlreadyAccepted
	}
	rows, err := loadCorpusRecords(ctx, tx, reviewID)
	if err != nil {
		return DuplicateDecision{}, err
	}
	preview, _, err := matchCorpus(ctx, tx, reviewID, protocol, rows)
	if err != nil {
		return DuplicateDecision{}, err
	}
	history, err := readDuplicateDecisions(ctx, tx, reviewID)
	if err != nil {
		return DuplicateDecision{}, err
	}
	if decisionBoundDigest(preview.PreviewDigest, history) != input.PreviewDigest {
		return DuplicateDecision{}, ErrCorpusPreviewStale
	}
	assessment, err := assessPreview(ctx, tx, reviewID, rows, preview)
	if err != nil {
		return DuplicateDecision{}, err
	}
	event, err := buildDuplicateDecision(actor, reviewID, protocol, input, preview, assessment, history)
	if err != nil {
		return DuplicateDecision{}, err
	}
	payloadRaw, err := json.Marshal(event)
	if err != nil {
		return DuplicateDecision{}, err
	}
	var payload map[string]any
	if json.Unmarshal(payloadRaw, &payload) != nil {
		return DuplicateDecision{}, ErrUnavailable
	}
	if err = appendWorkspaceAudit(ctx, tx, workspaceID, actor, "duplicate_decision", event.ID, "duplicate_decision", payload); err != nil {
		return DuplicateDecision{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_requests(actor,operation,request_key,request_hash,snapshot_id,response) VALUES(?,'duplicate_decision',?,?,NULL,?)`, actor, key, requestHash, payloadRaw); err != nil {
		return DuplicateDecision{}, err
	}
	if err = tx.Commit(); err != nil {
		return DuplicateDecision{}, err
	}
	return event, nil
}

func buildDuplicateDecision(actor, reviewID, protocol string, input DuplicateDecisionInput, preview CorpusPreview, assessment *DuplicateReviewPreview, history []DuplicateDecision) (DuplicateDecision, error) {
	var group *DuplicateReviewGroup
	for _, candidate := range append(append([]DuplicateReviewGroup{}, assessment.Groups...), assessment.CandidateComponents...) {
		if reflect.DeepEqual(candidate.Members, input.Members) {
			copy := candidate
			group = &copy
			break
		}
	}
	historicalGroup := false
	if group == nil && input.Action == "undo" {
		for i := len(history) - 1; i >= 0; i-- {
			if history[i].ID == input.SupersedesID && reflect.DeepEqual(history[i].Members, input.Members) {
				copy := history[i].Group
				copy.ConnectedComponent = nil
				group = &copy
				historicalGroup = true
				break
			}
		}
	}
	if group == nil {
		return DuplicateDecision{}, &CorpusInvalid{Field: "members", Message: "references do not match a current proposal"}
	}
	state, err := duplicateDecisionStates(history)
	if err != nil {
		return DuplicateDecision{}, err
	}
	groupKey, _ := json.Marshal(input.Members)
	current := state[string(groupKey)]
	if input.SupersedesID != current.Head {
		return DuplicateDecision{}, ErrConflict
	}
	undoID := ""
	if input.Action == "undo" {
		if len(current.Active) == 0 {
			return DuplicateDecision{}, ErrConflict
		}
		undoID = current.Active[len(current.Active)-1].ID
	}
	id, err := newID("DDC-")
	if err != nil {
		return DuplicateDecision{}, err
	}
	event := DuplicateDecision{UndoDecisionID: undoID, ProtocolFingerprint: protocol, ParserVersion: corpusParserVersion, ID: id, ReviewID: reviewID, Actor: actor, Timestamp: time.Now().UTC().Format(time.RFC3339Nano), RuleVersion: assessment.RuleVersion, Group: *group, DuplicateDecisionInput: input, Sources: []DuplicateDecisionSource{}, SourceDiagnostics: []DuplicateDecisionDiagnostics{}}
	if undoID != "" {
		for _, previous := range history {
			if previous.ID == undoID {
				event.PriorDecisionID = previous.ID
				event.PriorPreviewDigest = previous.PreviewDigest
				break
			}
		}
		if event.PriorDecisionID == "" {
			return DuplicateDecision{}, ErrUnavailable
		}
	}
	if historicalGroup {
		event.Group = DuplicateReviewGroup{}
	}
	relevant := append([]string(nil), input.Members...)
	relevantRefs := map[string]bool{}
	for _, ref := range relevant {
		relevantRefs[ref] = true
	}
	if group.ConnectedComponent != nil {
		index := *group.ConnectedComponent
		if index < 0 || index >= len(assessment.CandidateComponents) {
			return DuplicateDecision{}, ErrUnavailable
		}
		connected := assessment.CandidateComponents[index]
		event.Connected = &connected
		for _, ref := range connected.Members {
			if !relevantRefs[ref] {
				relevantRefs[ref] = true
				relevant = append(relevant, ref)
			}
		}
	}
	event.CandidateDigest = duplicateCandidateDigest(preview.CorpusMatching, relevant)
	sourceIDs := map[string]bool{}
	evidence := map[string]DuplicateOccurrenceEvidence{}
	for _, item := range assessment.Occurrences {
		if relevantRefs[item.Ref] {
			evidence[item.Ref] = item
			source := DuplicateDecisionSource{SourceName: item.SourceName, Ref: item.Ref, SourceID: item.SourceID, SourceSHA256: item.SourceSHA256, SourceFormat: item.SourceFormat, Position: item.Position}
			if len(item.Diagnostics) > 0 {
				raw, err := json.Marshal(item.Diagnostics)
				if err != nil {
					return DuplicateDecision{}, err
				}
				source.DiagnosticCount = len(item.Diagnostics)
				source.DiagnosticsSHA256 = digest(raw)
				for _, d := range item.Diagnostics {
					if !containsString(source.DiagnosticCodes, d.Code) {
						source.DiagnosticCodes = append(source.DiagnosticCodes, d.Code)
					}
				}
				sort.Strings(source.DiagnosticCodes)
			}
			if item.Discovery != nil {
				source.DiscoveryRunID = item.Discovery.RunID
				ordinal := item.Discovery.Ordinal
				source.DiscoveryOrdinal = &ordinal
			}
			event.Sources = append(event.Sources, source)
			sourceIDs[item.SourceID] = true
		}
	}
	if len(evidence) != len(relevant) {
		return DuplicateDecision{}, ErrUnavailable
	}
	for _, item := range assessment.SourceDiagnostics {
		if sourceIDs[item.SourceID] {
			raw, err := json.Marshal(item.Diagnostics)
			if err != nil {
				return DuplicateDecision{}, err
			}
			entry := DuplicateDecisionDiagnostics{SourceID: item.SourceID, Count: len(item.Diagnostics), SHA256: digest(raw), Codes: []string{}}
			for _, d := range item.Diagnostics {
				if !containsString(entry.Codes, d.Code) {
					entry.Codes = append(entry.Codes, d.Code)
				}
			}
			sort.Strings(entry.Codes)
			event.SourceDiagnostics = append(event.SourceDiagnostics, entry)
		}
	}
	for field, ref := range input.FieldSources {
		if !duplicateFieldPresent(field, evidence[ref]) {
			return DuplicateDecision{}, &CorpusInvalid{Field: "field_sources", Message: "selected source does not contain the field"}
		}
	}
	return event, nil
}

func containsString(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}

func readDuplicateDecisions(ctx context.Context, tx *sql.Tx, reviewID string) ([]DuplicateDecision, error) {
	rows, err := tx.QueryContext(ctx, `SELECT envelope FROM audit_events WHERE encoding='contract-v1' AND json_extract(CAST(envelope AS TEXT),'$.action')='duplicate_decision' ORDER BY sequence`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []DuplicateDecision{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var envelope struct {
			Action  string          `json:"action"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(raw, &envelope) != nil {
			return nil, ErrUnavailable
		}
		if envelope.Action != "duplicate_decision" {
			continue
		}
		var event DuplicateDecision
		if json.Unmarshal(envelope.Payload, &event) != nil {
			return nil, ErrUnavailable
		}
		if event.ReviewID == reviewID {
			events = append(events, event)
		}
	}
	return events, rows.Err()
}

func (s *Store) ListDuplicateDecisions(ctx context.Context, actor, workspaceID, reviewID string) ([]DuplicateDecision, error) {
	db, err := s.draftDB(ctx, actor, workspaceID)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = s.checkAuditChain(ctx, tx, workspaceID); err != nil {
		return nil, err
	}
	if _, _, err = corpusReviewConfirmed(ctx, tx, reviewID); err != nil {
		return nil, err
	}
	events, err := readDuplicateDecisions(ctx, tx, reviewID)
	if err != nil {
		return nil, err
	}
	return events, tx.Commit()
}

func duplicateFieldPresent(field string, e DuplicateOccurrenceEvidence) bool {
	switch field {
	case "title":
		return strings.TrimSpace(e.Record.Title) != ""
	case "authors":
		for _, author := range e.Record.Authors {
			if strings.TrimSpace(author) != "" {
				return true
			}
		}
		return false
	case "year":
		return e.Record.Year != nil
	case "abstract":
		return strings.TrimSpace(e.Record.Abstract) != ""
	case "venue":
		if e.Discovery != nil {
			return strings.TrimSpace(e.Discovery.Record.Venue) != ""
		}
		_, ok := duplicateVenue(e.Record.Fields)
		return ok
	case "publication_type":
		_, ok := duplicatePublicationType(e.Record.PublicationTypes)
		return ok
	}
	return false
}

func duplicateAvailableFields(e DuplicateOccurrenceEvidence) map[string]string {
	values := map[string]string{}
	for _, field := range []string{"title", "authors", "year", "abstract", "venue", "publication_type"} {
		if !duplicateFieldPresent(field, e) {
			continue
		}
		switch field {
		case "title":
			values[field] = e.Record.Title
		case "authors":
			values[field] = strings.Join(e.Record.Authors, "; ")
		case "year":
			values[field] = strconv.Itoa(*e.Record.Year)
		case "abstract":
			values[field] = e.Record.Abstract
		case "venue":
			if e.Discovery != nil {
				values[field] = e.Discovery.Record.Venue
			} else {
				for _, item := range e.Record.Fields {
					switch strings.ToUpper(item.Tag) {
					case "JO", "JF", "T2", "JT":
						if strings.TrimSpace(item.Value) != "" {
							values[field] = item.Value
						}
					}
					if values[field] != "" {
						break
					}
				}
			}
		case "publication_type":
			for _, item := range e.Record.PublicationTypes {
				if strings.TrimSpace(item) != "" {
					values[field] = item
					break
				}
			}
		}
	}
	return values
}

type duplicateDecisionState struct {
	Head   string
	Active []DuplicateDecision
}

func duplicateDecisionStates(events []DuplicateDecision) (map[string]duplicateDecisionState, error) {
	result := map[string]duplicateDecisionState{}
	for _, event := range events {
		raw, err := json.Marshal(event.Members)
		if err != nil {
			return nil, err
		}
		key := string(raw)
		state := result[key]
		if event.SupersedesID != state.Head {
			return nil, ErrUnavailable
		}
		if event.Action == "undo" {
			if len(state.Active) == 0 || event.UndoDecisionID != state.Active[len(state.Active)-1].ID {
				return nil, ErrUnavailable
			}
			state.Active = state.Active[:len(state.Active)-1]
		} else if event.Action == "confirm" || event.Action == "keep_separate" {
			state.Active = append(state.Active, event)
		} else {
			return nil, ErrUnavailable
		}
		state.Head = event.ID
		result[key] = state
	}
	return result, nil
}
