package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"
)

type DuplicateBatchProposal struct {
	Members []string `json:"members"`
	Reason  string   `json:"reason"`
}
type DuplicateBatchPreview struct {
	PreviewDigest string                   `json:"preview_digest"`
	Eligible      []DuplicateBatchProposal `json:"eligible"`
	Excluded      []DuplicateBatchProposal `json:"excluded"`
}

func buildDuplicateBatchPreview(preview CorpusPreview) DuplicateBatchPreview {
	result := DuplicateBatchPreview{PreviewDigest: preview.PreviewDigest, Eligible: []DuplicateBatchProposal{}, Excluded: []DuplicateBatchProposal{}}
	if preview.DuplicateReview == nil || preview.DecisionResolution == nil {
		return result
	}
	type assessed struct {
		proposal DuplicateBatchProposal
		eligible bool
	}
	all := []assessed{}
	byKey := map[string]int{}
	byRef := map[string][]int{}
	existing := map[string]bool{}
	for _, head := range preview.DecisionResolution.Heads {
		for _, ref := range head.Members {
			existing[ref] = true
		}
	}
	for _, group := range append(append([]DuplicateReviewGroup{}, preview.DuplicateReview.Groups...), preview.DuplicateReview.CandidateComponents...) {
		if len(group.Members) < 2 {
			continue
		}
		members := append([]string(nil), group.Members...)
		sort.Strings(members)
		raw, _ := json.Marshal(members)
		key := string(raw)
		eligible := group.Disposition == DuplicateAutomatic || group.Disposition == DuplicateBulkReview
		if index, ok := byKey[key]; ok {
			if !eligible {
				all[index].eligible = false
				all[index].proposal.Reason = group.Reason
			}
			continue
		}
		index := len(all)
		byKey[key] = index
		all = append(all, assessed{proposal: DuplicateBatchProposal{Members: members, Reason: group.Reason}, eligible: eligible})
		for _, ref := range members {
			byRef[ref] = append(byRef[ref], index)
		}
	}
	conflict := map[int]bool{}
	for _, indices := range byRef {
		if len(indices) > 1 {
			for _, index := range indices {
				conflict[index] = true
			}
		}
	}
	for i, item := range all {
		proposal := item.proposal
		if preview.DuplicateReview.CandidateListIncomplete {
			item.eligible = false
			proposal.Reason = "candidate suggestions are incomplete"
		} else if conflict[i] {
			item.eligible = false
			proposal.Reason = "overlaps another proposal"
		} else {
			for _, ref := range proposal.Members {
				if existing[ref] {
					item.eligible = false
					proposal.Reason = "a member has existing decision history"
					break
				}
			}
		}
		if item.eligible {
			result.Eligible = append(result.Eligible, proposal)
		} else {
			result.Excluded = append(result.Excluded, proposal)
		}
	}
	return result
}

func (s *Store) PreviewDuplicateBatch(ctx context.Context, actor, workspaceID, reviewID string) (DuplicateBatchPreview, error) {
	if _, err := s.GetCorpusSnapshot(ctx, actor, workspaceID, reviewID); err == nil {
		return DuplicateBatchPreview{}, ErrCorpusAlreadyAccepted
	} else if !errors.Is(err, ErrCorpusNotAccepted) {
		return DuplicateBatchPreview{}, err
	}
	preview, err := s.PreviewCorpus(ctx, actor, workspaceID, reviewID)
	if err != nil {
		return DuplicateBatchPreview{}, err
	}
	return buildDuplicateBatchPreview(preview), nil
}

const maxDuplicateBatch = 50

type DuplicateBatchSelection struct {
	Members        []string          `json:"members"`
	Representative string            `json:"representative"`
	FieldSources   map[string]string `json:"field_sources,omitempty"`
}
type DuplicateBatchInput struct {
	PreviewDigest string                    `json:"preview_digest"`
	Decisions     []DuplicateBatchSelection `json:"decisions"`
	Rationale     string                    `json:"rationale"`
}
type DuplicateBatchUndoInput struct {
	PreviewDigest string `json:"preview_digest"`
	Rationale     string `json:"rationale"`
}
type DuplicateBatchReceipt struct {
	ID              string              `json:"id"`
	ReviewID        string              `json:"review_id"`
	Actor           string              `json:"actor"`
	Action          string              `json:"action"`
	OriginalBatchID string              `json:"original_batch_id,omitempty"`
	Decisions       []DuplicateDecision `json:"decisions"`
}
type duplicateBatchAudit struct {
	ReviewID        string   `json:"review_id"`
	Actor           string   `json:"actor"`
	RequestHash     string   `json:"request_hash"`
	OriginalBatchID string   `json:"original_batch_id,omitempty"`
	ChildIDs        []string `json:"child_ids"`
}

func cleanBatchRationale(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > 1000 {
		return "", &CorpusInvalid{Field: "rationale", Message: "provide a rationale of at most 1000 characters"}
	}
	return value, nil
}
func normalizeBatchInput(input DuplicateBatchInput) (DuplicateBatchInput, error) {
	var err error
	input.Rationale, err = cleanBatchRationale(input.Rationale)
	if err != nil {
		return input, err
	}
	if input.PreviewDigest == "" || len(input.Decisions) == 0 || len(input.Decisions) > maxDuplicateBatch {
		return input, &CorpusInvalid{Field: "decisions", Message: "choose between 1 and 50 eligible groups"}
	}
	input.Decisions = append([]DuplicateBatchSelection(nil), input.Decisions...)
	seen := map[string]bool{}
	for i := range input.Decisions {
		selection := &input.Decisions[i]
		selection.Members = append([]string(nil), selection.Members...)
		sort.Strings(selection.Members)
		if len(selection.Members) < 2 {
			return input, &CorpusInvalid{Field: "members", Message: "choose an eligible group"}
		}
		for _, ref := range selection.Members {
			if ref == "" || seen[ref] {
				return input, &CorpusInvalid{Field: "members", Message: "groups must be distinct and non-overlapping"}
			}
			seen[ref] = true
		}
		if !containsString(selection.Members, selection.Representative) {
			return input, &CorpusInvalid{Field: "representative", Message: "choose a member for each group"}
		}
		if len(selection.FieldSources) == 0 {
			selection.FieldSources = nil
		}
		for _, ref := range selection.FieldSources {
			if !containsString(selection.Members, ref) {
				return input, &CorpusInvalid{Field: "field_sources", Message: "choose a source from the group"}
			}
		}
	}
	sort.Slice(input.Decisions, func(i, j int) bool { return input.Decisions[i].Members[0] < input.Decisions[j].Members[0] })
	return input, nil
}

func readDuplicateBatchAudit(ctx context.Context, tx *sql.Tx, id, action string) (duplicateBatchAudit, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT envelope FROM audit_events WHERE encoding='contract-v1' AND json_extract(CAST(envelope AS TEXT),'$.action')=? AND json_extract(CAST(envelope AS TEXT),'$.object_id')=?`, action, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return duplicateBatchAudit{}, ErrNotFound
	}
	if err != nil {
		return duplicateBatchAudit{}, err
	}
	var envelope struct {
		Actor   string              `json:"actor_id"`
		Payload duplicateBatchAudit `json:"payload"`
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Actor == "" || envelope.Actor != envelope.Payload.Actor || envelope.Payload.ReviewID == "" || len(envelope.Payload.ChildIDs) == 0 {
		return duplicateBatchAudit{}, ErrUnavailable
	}
	return envelope.Payload, nil
}

func replayDuplicateBatch(ctx context.Context, tx *sql.Tx, actor, reviewID, key, operation, requestHash string) (DuplicateBatchReceipt, bool, error) {
	var storedHash string
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT request_hash,response FROM corpus_requests WHERE actor=? AND operation=? AND request_key=?`, actor, operation, key).Scan(&storedHash, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return DuplicateBatchReceipt{}, false, nil
	}
	if err != nil {
		return DuplicateBatchReceipt{}, false, err
	}
	if storedHash != requestHash {
		return DuplicateBatchReceipt{}, false, ErrConflict
	}
	var receipt DuplicateBatchReceipt
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if !json.Valid(raw) || dec.Decode(&receipt) != nil || receipt.ID == "" || receipt.Actor != actor || receipt.ReviewID != reviewID || receipt.Action != operation {
		return DuplicateBatchReceipt{}, false, ErrUnavailable
	}
	audit, err := readDuplicateBatchAudit(ctx, tx, receipt.ID, operation)
	if err != nil || audit.ReviewID != reviewID || audit.Actor != actor || audit.RequestHash != requestHash || audit.OriginalBatchID != receipt.OriginalBatchID || len(audit.ChildIDs) != len(receipt.Decisions) {
		return DuplicateBatchReceipt{}, false, ErrUnavailable
	}
	history, err := readDuplicateDecisions(ctx, tx, reviewID)
	if err != nil {
		return DuplicateBatchReceipt{}, false, err
	}
	events := map[string]DuplicateDecision{}
	for _, event := range history {
		if _, ok := events[event.ID]; ok {
			return DuplicateBatchReceipt{}, false, ErrUnavailable
		}
		events[event.ID] = event
	}
	for i, id := range audit.ChildIDs {
		event, ok := events[id]
		if !ok || !reflect.DeepEqual(event, receipt.Decisions[i]) {
			return DuplicateBatchReceipt{}, false, ErrUnavailable
		}
	}
	return receipt, true, nil
}

func appendDuplicateBatch(ctx context.Context, tx *sql.Tx, workspaceID, actor, reviewID, key, operation, requestHash, original string, events []DuplicateDecision) (DuplicateBatchReceipt, error) {
	id, err := newID("DBT-")
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	ids := make([]string, 0, len(events))
	for _, event := range events {
		raw, err := json.Marshal(event)
		if err != nil {
			return DuplicateBatchReceipt{}, err
		}
		var payload map[string]any
		if json.Unmarshal(raw, &payload) != nil {
			return DuplicateBatchReceipt{}, ErrUnavailable
		}
		if err = appendWorkspaceAudit(ctx, tx, workspaceID, actor, "duplicate_decision", event.ID, "duplicate_decision", payload); err != nil {
			return DuplicateBatchReceipt{}, err
		}
		ids = append(ids, event.ID)
	}
	audit := map[string]any{"review_id": reviewID, "actor": actor, "request_hash": requestHash, "original_batch_id": original, "child_ids": ids}
	if err = appendWorkspaceAudit(ctx, tx, workspaceID, actor, "duplicate_batch", id, operation, audit); err != nil {
		return DuplicateBatchReceipt{}, err
	}
	receipt := DuplicateBatchReceipt{ID: id, ReviewID: reviewID, Actor: actor, Action: operation, OriginalBatchID: original, Decisions: events}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_requests(actor,operation,request_key,request_hash,snapshot_id,response) VALUES(?,?,?,?,NULL,?)`, actor, operation, key, requestHash, raw); err != nil {
		return DuplicateBatchReceipt{}, err
	}
	return receipt, nil
}

type duplicateBatchContext struct {
	Protocol   string
	Preview    CorpusPreview
	Assessment *DuplicateReviewPreview
	History    []DuplicateDecision
	Projection DecisionResolutionPreview
}

func loadDuplicateBatchContext(ctx context.Context, tx *sql.Tx, reviewID, digestValue string) (duplicateBatchContext, error) {
	var out duplicateBatchContext
	protocol, _, err := corpusReviewConfirmed(ctx, tx, reviewID)
	if err != nil {
		return out, err
	}
	out.Protocol = protocol
	var accepted int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM corpus_snapshots WHERE review_id=?`, reviewID).Scan(&accepted); err != nil {
		return out, err
	}
	if accepted != 0 {
		return out, ErrCorpusAlreadyAccepted
	}
	rows, err := loadCorpusRecords(ctx, tx, reviewID)
	if err != nil {
		return out, err
	}
	preview, _, err := matchCorpus(ctx, tx, reviewID, protocol, rows)
	if err != nil {
		return out, err
	}
	history, err := readDuplicateDecisions(ctx, tx, reviewID)
	if err != nil {
		return out, err
	}
	bound := decisionBoundDigest(preview.PreviewDigest, history)
	if bound != digestValue {
		return out, ErrCorpusPreviewStale
	}
	assessment, err := assessPreview(ctx, tx, reviewID, rows, preview)
	if err != nil {
		return out, err
	}
	projection, err := projectDuplicateDecisions(preview.Studies, history)
	if err != nil {
		return out, err
	}
	preview.PreviewDigest = bound
	preview.DuplicateReview = assessment
	preview.DecisionResolution = &projection
	out.Preview = preview
	out.Assessment = assessment
	out.History = history
	out.Projection = projection
	return out, nil
}

func (s *Store) RecordDuplicateBatch(ctx context.Context, actor, workspaceID, reviewID, key string, input DuplicateBatchInput) (DuplicateBatchReceipt, error) {
	if actor == "" || key == "" {
		return DuplicateBatchReceipt{}, &CorpusInvalid{Field: "idempotency_key", Message: "actor and idempotency key required"}
	}
	input, err := normalizeBatchInput(input)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	raw, err := json.Marshal(struct {
		ReviewID string              `json:"review_id"`
		Input    DuplicateBatchInput `json:"input"`
	}{reviewID, input})
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	requestHash := digest(raw)
	db, err := s.draftDB(ctx, actor, workspaceID)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE drafts SET state=state WHERE 0`); err != nil {
		return DuplicateBatchReceipt{}, err
	}
	if err = s.checkAuditChain(ctx, tx, workspaceID); err != nil {
		return DuplicateBatchReceipt{}, err
	}
	if stored, found, err := replayDuplicateBatch(ctx, tx, actor, reviewID, key, "duplicate_batch", requestHash); err != nil {
		return DuplicateBatchReceipt{}, err
	} else if found {
		return stored, nil
	}
	state, err := loadDuplicateBatchContext(ctx, tx, reviewID, input.PreviewDigest)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	batchPreview := buildDuplicateBatchPreview(state.Preview)
	eligible := map[string]bool{}
	for _, proposal := range batchPreview.Eligible {
		raw, _ := json.Marshal(proposal.Members)
		eligible[string(raw)] = true
	}
	events := make([]DuplicateDecision, 0, len(input.Decisions))
	ids := map[string]bool{}
	for _, selection := range input.Decisions {
		raw, _ := json.Marshal(selection.Members)
		if !eligible[string(raw)] {
			return DuplicateBatchReceipt{}, &CorpusInvalid{Field: "decisions", Message: "a selected group is not eligible for batch approval"}
		}
		decision := DuplicateDecisionInput{PreviewDigest: input.PreviewDigest, Members: selection.Members, Action: "confirm", Representative: selection.Representative, FieldSources: selection.FieldSources, Rationale: input.Rationale}
		event, err := buildDuplicateDecision(actor, reviewID, state.Protocol, decision, state.Preview, state.Assessment, state.History)
		if err != nil {
			return DuplicateBatchReceipt{}, err
		}
		if ids[event.ID] {
			return DuplicateBatchReceipt{}, ErrUnavailable
		}
		ids[event.ID] = true
		events = append(events, event)
	}
	combined := append(append([]DuplicateDecision{}, state.History...), events...)
	projection, err := projectDuplicateDecisions(state.Preview.Studies, combined)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	for _, conflict := range projection.Conflicts {
		for _, id := range conflict.DecisionIDs {
			if ids[id] {
				return DuplicateBatchReceipt{}, &CorpusInvalid{Field: "decisions", Message: "selected groups conflict or overlap"}
			}
		}
	}
	receipt, err := appendDuplicateBatch(ctx, tx, workspaceID, actor, reviewID, key, "duplicate_batch", requestHash, "", events)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	if err = tx.Commit(); err != nil {
		return DuplicateBatchReceipt{}, err
	}
	return receipt, nil
}

func (s *Store) UndoDuplicateBatch(ctx context.Context, actor, workspaceID, reviewID, batchID, key string, input DuplicateBatchUndoInput) (DuplicateBatchReceipt, error) {
	if actor == "" || key == "" || batchID == "" {
		return DuplicateBatchReceipt{}, &CorpusInvalid{Field: "idempotency_key", Message: "actor, batch and idempotency key required"}
	}
	var err error
	input.Rationale, err = cleanBatchRationale(input.Rationale)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	if input.PreviewDigest == "" {
		return DuplicateBatchReceipt{}, &CorpusInvalid{Field: "preview_digest", Message: "refresh the preview before undo"}
	}
	raw, err := json.Marshal(struct {
		ReviewID string                  `json:"review_id"`
		BatchID  string                  `json:"batch_id"`
		Input    DuplicateBatchUndoInput `json:"input"`
	}{reviewID, batchID, input})
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	requestHash := digest(raw)
	db, err := s.draftDB(ctx, actor, workspaceID)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE drafts SET state=state WHERE 0`); err != nil {
		return DuplicateBatchReceipt{}, err
	}
	if err = s.checkAuditChain(ctx, tx, workspaceID); err != nil {
		return DuplicateBatchReceipt{}, err
	}
	if stored, found, err := replayDuplicateBatch(ctx, tx, actor, reviewID, key, "duplicate_batch_undo", requestHash); err != nil {
		return DuplicateBatchReceipt{}, err
	} else if found {
		return stored, nil
	}
	original, err := readDuplicateBatchAudit(ctx, tx, batchID, "duplicate_batch")
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	if original.ReviewID != reviewID {
		return DuplicateBatchReceipt{}, ErrNotFound
	}
	state, err := loadDuplicateBatchContext(ctx, tx, reviewID, input.PreviewDigest)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	active, err := duplicateDecisionStates(state.History)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	byID := map[string]DuplicateDecision{}
	for _, event := range state.History {
		if _, ok := byID[event.ID]; ok {
			return DuplicateBatchReceipt{}, ErrUnavailable
		}
		byID[event.ID] = event
	}
	events := make([]DuplicateDecision, 0, len(original.ChildIDs))
	seen := map[string]bool{}
	for _, id := range original.ChildIDs {
		child, ok := byID[id]
		if !ok || child.Action != "confirm" || child.Actor != original.Actor || seen[id] {
			return DuplicateBatchReceipt{}, ErrUnavailable
		}
		seen[id] = true
		memberRaw, _ := json.Marshal(child.Members)
		current := active[string(memberRaw)]
		if current.Head != child.ID || len(current.Active) == 0 || current.Active[len(current.Active)-1].ID != child.ID {
			return DuplicateBatchReceipt{}, ErrConflict
		}
		undo := DuplicateDecisionInput{PreviewDigest: input.PreviewDigest, Members: child.Members, Action: "undo", SupersedesID: child.ID, Rationale: input.Rationale}
		event, err := buildDuplicateDecision(actor, reviewID, state.Protocol, undo, state.Preview, state.Assessment, state.History)
		if err != nil {
			return DuplicateBatchReceipt{}, err
		}
		events = append(events, event)
	}
	if len(events) == 0 || len(events) > maxDuplicateBatch {
		return DuplicateBatchReceipt{}, ErrUnavailable
	}
	receipt, err := appendDuplicateBatch(ctx, tx, workspaceID, actor, reviewID, key, "duplicate_batch_undo", requestHash, batchID, events)
	if err != nil {
		return DuplicateBatchReceipt{}, err
	}
	if err = tx.Commit(); err != nil {
		return DuplicateBatchReceipt{}, err
	}
	return receipt, nil
}

type DuplicateBatchSummary struct {
	ID         string                          `json:"id"`
	Actor      string                          `json:"actor"`
	Decisions  []DuplicateBatchSummaryDecision `json:"decisions"`
	CanUndo    bool                            `json:"can_undo"`
	UndoReason string                          `json:"undo_reason,omitempty"`
}
type DuplicateBatchSummaryDecision struct {
	ID      string   `json:"id"`
	Members []string `json:"members"`
}

func (s *Store) ListDuplicateBatches(ctx context.Context, actor, workspaceID, reviewID string) ([]DuplicateBatchSummary, error) {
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
	history, err := readDuplicateDecisions(ctx, tx, reviewID)
	if err != nil {
		return nil, err
	}
	states, err := duplicateDecisionStates(history)
	if err != nil {
		return nil, err
	}
	byID := map[string]DuplicateDecision{}
	for _, event := range history {
		if _, exists := byID[event.ID]; exists {
			return nil, ErrUnavailable
		}
		byID[event.ID] = event
	}
	var accepted int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM corpus_snapshots WHERE review_id=?`, reviewID).Scan(&accepted); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT envelope FROM audit_events WHERE encoding='contract-v1' AND json_extract(CAST(envelope AS TEXT),'$.action') IN ('duplicate_batch','duplicate_batch_undo') AND json_extract(CAST(envelope AS TEXT),'$.payload.review_id')=? ORDER BY sequence`, reviewID)
	if err != nil {
		return nil, err
	}
	var rawEvents [][]byte
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, err
		}
		rawEvents = append(rawEvents, raw)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	result := []DuplicateBatchSummary{}
	undone := map[string][]string{}
	for _, raw := range rawEvents {
		var event struct {
			Action  string              `json:"action"`
			Payload duplicateBatchAudit `json:"payload"`
		}
		if json.Unmarshal(raw, &event) != nil {
			return nil, ErrUnavailable
		}
		if event.Action == "duplicate_batch_undo" {
			if event.Payload.OriginalBatchID == "" || len(event.Payload.ChildIDs) == 0 || undone[event.Payload.OriginalBatchID] != nil {
				return nil, ErrUnavailable
			}
			undone[event.Payload.OriginalBatchID] = event.Payload.ChildIDs
		}
	}
	for _, raw := range rawEvents {
		var event struct {
			Action  string              `json:"action"`
			ID      string              `json:"object_id"`
			Actor   string              `json:"actor_id"`
			Payload duplicateBatchAudit `json:"payload"`
		}
		if json.Unmarshal(raw, &event) != nil || event.ID == "" || event.Actor == "" || event.Actor != event.Payload.Actor || event.Payload.ReviewID != reviewID || event.Payload.RequestHash == "" || len(event.Payload.ChildIDs) == 0 || len(event.Payload.ChildIDs) > maxDuplicateBatch {
			return nil, ErrUnavailable
		}
		if event.Action == "duplicate_batch_undo" {
			continue
		}
		item := DuplicateBatchSummary{ID: event.ID, Actor: event.Actor, Decisions: []DuplicateBatchSummaryDecision{}, CanUndo: accepted == 0}
		if accepted != 0 {
			item.UndoReason = "the corpus has been accepted"
		}
		seen := map[string]bool{}
		for _, id := range event.Payload.ChildIDs {
			child, ok := byID[id]
			if !ok || child.Action != "confirm" || child.Actor != event.Actor || seen[id] {
				return nil, ErrUnavailable
			}
			seen[id] = true
			item.Decisions = append(item.Decisions, DuplicateBatchSummaryDecision{ID: id, Members: child.Members})
			raw, _ := json.Marshal(child.Members)
			state := states[string(raw)]
			if state.Head != id || len(state.Active) == 0 || state.Active[len(state.Active)-1].ID != id {
				item.CanUndo = false
				if item.UndoReason == "" {
					item.UndoReason = "one or more decisions have changed; undo them individually"
				}
			}
		}
		if undoIDs := undone[event.ID]; undoIDs != nil {
			if len(undoIDs) != len(event.Payload.ChildIDs) {
				return nil, ErrUnavailable
			}
			for i, undoID := range undoIDs {
				undo, ok := byID[undoID]
				if !ok || undo.Action != "undo" || undo.SupersedesID != event.Payload.ChildIDs[i] {
					return nil, ErrUnavailable
				}
			}
			item.CanUndo = false
			item.UndoReason = "this batch was undone"
		}
		result = append(result, item)
	}
	return result, tx.Commit()
}
