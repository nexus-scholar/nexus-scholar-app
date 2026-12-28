package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nexus-scholar/scholar-corpus/corpus"
)

var (
	ErrCorpusDecisionUnapplied  = errors.New("duplicate decisions have not been applied")
	ErrCorpusAlreadyAccepted    = errors.New("corpus already accepted for this review")
	ErrCorpusReviewNotConfirmed = errors.New("review has no confirmed protocol")
	ErrCorpusNotAccepted        = errors.New("corpus has not been accepted for this review")
	ErrCorpusTooLarge           = errors.New("corpus source exceeds the maximum size")
	ErrCorpusPreviewStale       = errors.New("corpus preview is out of date")
	ErrCorpusEmpty              = errors.New("corpus has no staged records to accept")
	ErrCorpusInvalid            = errors.New("invalid corpus source")
	ErrCorpusDiscoveryScope     = errors.New("discovery run is not bound to this review")
	ErrCorpusDiscoveryNotReady  = errors.New("discovery run has no stageable result")
	ErrCorpusDiscoveryEmpty     = errors.New("discovery run returned no records")
)

const MaxCorpusSourceBytes = 16 << 20

const corpusDedupAlgorithmVersion = corpus.MatchProfileVersion

type CorpusDiagnostic struct {
	Position int    `json:"position"`
	Line     int    `json:"line"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type CorpusRecord struct {
	Discovery          *DiscoveryOccurrence `json:"discovery,omitempty"`
	OccurrenceRef      string               `json:"occurrence_ref"`
	ID                 string               `json:"id"`
	SourceID           string               `json:"source_id"`
	Position           int                  `json:"position"`
	Title              *string              `json:"title,omitempty"`
	Authors            []string             `json:"authors"`
	FirstAuthorSurname *string              `json:"first_author_surname,omitempty"`
	Year               *int                 `json:"year,omitempty"`
	DOIOriginal        *string              `json:"doi_original,omitempty"`
	DOINormalized      *string              `json:"doi_normalized,omitempty"`
	PubmedID           *string              `json:"pubmed_id,omitempty"`
	Abstract           *string              `json:"abstract,omitempty"`
}

type CorpusSource struct {
	ParserVersion  string             `json:"parser_version"`
	ID             string             `json:"id"`
	ReviewID       string             `json:"review_id"`
	Label          string             `json:"label"`
	Format         string             `json:"format"`
	FileName       string             `json:"file_name"`
	SHA256         string             `json:"sha256"`
	ByteSize       int64              `json:"byte_size"`
	StagingSeq     int                `json:"staging_seq"`
	DiscoveryRunID string             `json:"discovery_run_id,omitempty"`
	CreatedBy      string             `json:"created_by"`
	CreatedAt      string             `json:"created_at"`
	RecordCount    int                `json:"record_count"`
	Records        []CorpusRecord     `json:"records"`
	Diagnostics    []CorpusDiagnostic `json:"diagnostics"`
}

type CorpusStudy struct {
	ResolvedFields         *ResolvedStudyFields `json:"resolved_fields,omitempty"`
	AbstractFrom           string               `json:"abstract_from,omitempty"`
	ID                     string               `json:"id"`
	SnapshotID             string               `json:"snapshot_id,omitempty"`
	RepresentativeRecordID string               `json:"representative_record_id"`
	DisplayAbstract        *string              `json:"display_abstract,omitempty"`
	Rule                   string               `json:"rule"`
	Records                []CorpusRecord       `json:"records"`
}

type CorpusPreview struct {
	TitleAdvisories    []corpus.DOITitleAdvisory  `json:"-"`
	DecisionResolution *DecisionResolutionPreview `json:"decision_resolution,omitempty"`
	DuplicateReview    *DuplicateReviewPreview    `json:"duplicate_review,omitempty"`
	CorpusMatching
	PreviewDigest string        `json:"preview_digest"`
	RecordCount   int           `json:"record_count"`
	StudyCount    int           `json:"study_count"`
	Studies       []CorpusStudy `json:"studies"`
}

type CorpusSnapshot struct {
	Resolution *CorpusResolutionBinding `json:"resolution,omitempty"`
	CorpusMatching
	ID                    string        `json:"id"`
	ReviewID              string        `json:"review_id"`
	ProtocolFingerprint   string        `json:"protocol_fingerprint"`
	ProtocolVersion       int           `json:"protocol_version"`
	DedupAlgorithmVersion string        `json:"dedup_algorithm_version"`
	RecordCount           int           `json:"record_count"`
	StudyCount            int           `json:"study_count"`
	Fingerprint           string        `json:"fingerprint"`
	CreatedBy             string        `json:"created_by"`
	CreatedAt             string        `json:"created_at"`
	Studies               []CorpusStudy `json:"studies"`
}

// corpusReviewConfirmed resolves the approved protocol binding for a review.
// A review id that names an existing but unconfirmed draft is a distinct
// refusal from an unknown review in another workspace.
func corpusReviewConfirmed(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, reviewID string) (fingerprint string, version int, err error) {
	var fp string
	var ver int
	err = q.QueryRowContext(ctx, `SELECT p.fingerprint,p.version FROM protocol_versions p JOIN reviews r ON r.id=p.review_id WHERE p.review_id=?`, reviewID).Scan(&fp, &ver)
	if err == nil {
		return fp, ver, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", 0, err
	}
	var count int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM reviews WHERE id=?`, reviewID).Scan(&count); err != nil {
		return "", 0, err
	}
	if count > 0 {
		return "", 0, ErrCorpusReviewNotConfirmed
	}
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM drafts WHERE id=?`, reviewID).Scan(&count); err != nil {
		return "", 0, err
	}
	if count > 0 {
		return "", 0, ErrCorpusReviewNotConfirmed
	}
	return "", 0, ErrNotFound
}

func appendWorkspaceAudit(ctx context.Context, tx *sql.Tx, workspaceID, actor, objectKind, objectID, action string, payload map[string]any) error {
	var sequence int64
	var previous string
	if err := tx.QueryRowContext(ctx, `SELECT sequence,event_hash FROM audit_events ORDER BY sequence DESC LIMIT 1`).Scan(&sequence, &previous); err != nil {
		return err
	}
	eventID, err := newID("EVT-")
	if err != nil {
		return err
	}
	operationID, err := newID("OP-")
	if err != nil {
		return err
	}
	event := map[string]any{
		"action": action, "actor_id": actor, "actor_kind": "local", "event_id": eventID,
		"object_id": objectID, "object_kind": objectKind, "operation_id": operationID,
		"payload": payload, "payload_version": 1, "previous_hash": previous,
		"sequence": sequence + 1, "timestamp": time.Now().UTC().Format(time.RFC3339Nano), "workspace_id": workspaceID,
	}
	raw, err := canonicalCreationJSON(event)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_events(sequence,event_id,encoding,envelope,event_hash) VALUES(?,?,'contract-v1',?,?)`, sequence+1, eventID, raw, digest(raw))
	return err
}

func nullString(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

func nullInt(value *int) sql.NullInt64 {
	if value == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*value), Valid: true}
}

func strFromNull(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copy := value.String
	return &copy
}

func intFromNull(value sql.NullInt64) *int {
	if !value.Valid {
		return nil
	}
	result := int(value.Int64)
	return &result
}

// StageSource parses and persists one offline RIS/NBIB export for a review
// with a confirmed protocol. The original bytes are stored verbatim in the
// workspace database. Staging is idempotent by (actor, key); a different
// payload under the same key conflicts, and staging after acceptance is
// refused with ErrCorpusAlreadyAccepted.
func (s *Store) StageSource(ctx context.Context, actor, workspaceID, reviewID, key, label, fileName string, content []byte) (CorpusSource, error) {
	return s.stageSource(ctx, actor, workspaceID, reviewID, key, label, fileName, content, "")
}

func (s *Store) stageSource(ctx context.Context, actor, workspaceID, reviewID, key, label, fileName string, content []byte, discoveryRunID string) (CorpusSource, error) {
	label = strings.TrimSpace(label)
	if actor == "" || key == "" {
		return CorpusSource{}, &CorpusInvalid{Field: "idempotency_key", Message: "actor and idempotency key required"}
	}
	if label == "" || utf8.RuneCountInString(label) > 200 || !utf8.ValidString(label) {
		return CorpusSource{}, &CorpusInvalid{Field: "label", Message: "provide a label of at most 200 characters"}
	}
	fileName = strings.TrimSpace(fileName)
	if fileName == "" || utf8.RuneCountInString(fileName) > 255 || !utf8.ValidString(fileName) {
		return CorpusSource{}, &CorpusInvalid{Field: "file", Message: "provide a file name"}
	}
	db, err := s.draftDB(ctx, actor, workspaceID)
	if err != nil {
		return CorpusSource{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return CorpusSource{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE drafts SET state=state WHERE 0`); err != nil {
		return CorpusSource{}, err
	}
	if err = s.checkAuditChain(ctx, tx, workspaceID); err != nil {
		return CorpusSource{}, err
	}
	var items []DiscoveryOccurrence
	if discoveryRunID != "" {
		items, err = discoveryOccurrences(ctx, tx, reviewID, discoveryRunID)
		if err != nil {
			return CorpusSource{}, err
		}
		content, err = json.Marshal(items)
		if err != nil {
			return CorpusSource{}, err
		}
	}
	if len(content) == 0 {
		return CorpusSource{}, &CorpusInvalid{Field: "file", Message: "the corpus file is empty"}
	}
	if len(content) > MaxCorpusSourceBytes {
		return CorpusSource{}, ErrCorpusTooLarge
	}
	contentDigest := digest(content)
	request := map[string]any{
		"review_id": reviewID, "label": label, "file_name": fileName, "content_sha256": contentDigest,
	}
	if discoveryRunID != "" {
		request["discovery_run_id"] = discoveryRunID
	}
	requestRaw, _ := json.Marshal(request)
	requestHash := digest(requestRaw)

	var storedHash string
	var storedResponse []byte
	err = tx.QueryRowContext(ctx, `SELECT request_hash,response FROM corpus_requests WHERE actor=? AND operation='stage' AND request_key=?`, actor, key).Scan(&storedHash, &storedResponse)
	if err == nil {
		if storedHash != requestHash {
			return CorpusSource{}, ErrConflict
		}
		var result CorpusSource
		if json.Unmarshal(storedResponse, &result) != nil {
			return CorpusSource{}, ErrUnavailable
		}
		return result, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CorpusSource{}, err
	}
	var parsed corpus.Parsed
	if discoveryRunID != "" {
		parsed.Format = "discovery"
		for _, item := range items {
			parsed.Records = append(parsed.Records, discoveryInput(item))
		}
	} else {
		parsed, err = corpus.Parse(fileName, content)
		if err != nil {
			return CorpusSource{}, err
		}
	}
	if _, _, err = corpusReviewConfirmed(ctx, tx, reviewID); err != nil {
		return CorpusSource{}, err
	}
	if err = checkCorpusParser(ctx, tx, reviewID); err != nil {
		return CorpusSource{}, err
	}
	var accepted int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM corpus_snapshots WHERE review_id=?`, reviewID).Scan(&accepted); err != nil {
		return CorpusSource{}, err
	}
	if accepted > 0 {
		return CorpusSource{}, ErrCorpusAlreadyAccepted
	}
	sourceID, err := newID("SRC-")
	if err != nil {
		return CorpusSource{}, err
	}
	var stagingSeq int
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(max(staging_seq),0)+1 FROM corpus_sources WHERE review_id=?`, reviewID).Scan(&stagingSeq); err != nil {
		return CorpusSource{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_sources(id,review_id,label,format,file_name,original_bytes,sha256,byte_size,staging_seq,discovery_run_id,created_by,created_at,parser_version) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		sourceID, reviewID, label, parsed.Format, fileName, content, contentDigest, len(content), stagingSeq, discoveryRunID, actor, now, corpusParserVersion); err != nil {
		return CorpusSource{}, err
	}
	records := make([]CorpusRecord, 0, len(parsed.Records))
	for _, input := range parsed.Records {
		record := projectRecord(input, stagingSeq)
		if items != nil {
			record.Discovery = &items[input.Position-1]
		}
		identifiers, _ := json.Marshal(input.Identifiers)
		recordID, err := newID("REC-")
		if err != nil {
			return CorpusSource{}, err
		}
		authorsRaw, _ := json.Marshal(record.Authors)
		if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_records(id,source_id,position,title,authors,first_author_surname,year,doi_original,doi_normalized,pubmed_id,abstract,identifiers) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			recordID, sourceID, record.Position, nullString(record.Title), string(authorsRaw), nullString(record.FirstAuthorSurname), nullInt(record.Year), nullString(record.DOIOriginal), nullString(record.DOINormalized), nullString(record.PubmedID), nullString(record.Abstract), identifiers); err != nil {
			return CorpusSource{}, err
		}
		record.ID, record.SourceID = recordID, sourceID
		records = append(records, record)
	}
	diagnostics := make([]CorpusDiagnostic, 0, len(parsed.Diagnostics))
	for _, diagnostic := range parsed.Diagnostics {
		if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_diagnostics(source_id,line,code,message,position) VALUES(?,?,?,?,?)`, sourceID, diagnostic.Line, diagnostic.Code, diagnostic.Message, diagnostic.Position); err != nil {
			return CorpusSource{}, err
		}
		diagnostics = append(diagnostics, CorpusDiagnostic{Position: diagnostic.Position, Line: diagnostic.Line, Code: diagnostic.Code, Message: diagnostic.Message})
	}
	result := CorpusSource{
		ParserVersion: corpusParserVersion,
		ID:            sourceID, ReviewID: reviewID, Label: label, Format: parsed.Format, FileName: fileName,
		SHA256: contentDigest, ByteSize: int64(len(content)), StagingSeq: stagingSeq,
		DiscoveryRunID: discoveryRunID, CreatedBy: actor, CreatedAt: now,
		RecordCount: len(records), Records: records, Diagnostics: diagnostics,
	}
	payload := map[string]any{
		"review_id": reviewID, "format": parsed.Format, "record_count": len(records),
		"parser_version": corpusParserVersion, "diagnostic_count": len(diagnostics), "sha256": contentDigest, "byte_size": len(content), "staging_seq": stagingSeq,
	}
	if discoveryRunID != "" {
		payload["discovery_run_id"] = discoveryRunID
	}
	if err = appendWorkspaceAudit(ctx, tx, workspaceID, actor, "corpus_source", sourceID, "corpus_stage", payload); err != nil {
		return CorpusSource{}, err
	}
	response, err := json.Marshal(result)
	if err != nil {
		return CorpusSource{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_requests(actor,operation,request_key,request_hash,snapshot_id,response) VALUES(?,'stage',?,?,NULL,?)`, actor, key, requestHash, response); err != nil {
		return CorpusSource{}, err
	}
	if err = tx.Commit(); err != nil {
		return CorpusSource{}, err
	}
	return result, nil
}

type CorpusInvalid struct{ Field, Message string }

func (e *CorpusInvalid) Error() string { return e.Message }

type corpusRecordRow struct {
	record      CorpusRecord
	identifiers []corpus.Identifier
	stagingSeq  int
}

const corpusRecordColumns = `r.id,r.source_id,r.position,r.title,r.authors,r.first_author_surname,r.year,r.doi_original,r.doi_normalized,r.pubmed_id,r.abstract,r.identifiers,s.staging_seq`

func scanCorpusRecordRow(scanner interface{ Scan(...any) error }) (corpusRecordRow, error) {
	var row corpusRecordRow
	var title, surname, doiOrig, doiNorm, pubmed, abstract sql.NullString
	var year sql.NullInt64
	var authorsRaw, identifiers []byte
	err := scanner.Scan(&row.record.ID, &row.record.SourceID, &row.record.Position, &title, &authorsRaw, &surname, &year, &doiOrig, &doiNorm, &pubmed, &abstract, &identifiers, &row.stagingSeq)
	if err != nil {
		return row, err
	}
	if identifiers != nil {
		if json.Unmarshal(identifiers, &row.identifiers) != nil {
			return row, ErrUnavailable
		}
		row.record.OccurrenceRef = occurrenceRef(row.stagingSeq, row.record.Position)
	}
	row.record.Title = strFromNull(title)
	row.record.FirstAuthorSurname = strFromNull(surname)
	row.record.Year = intFromNull(year)
	row.record.DOIOriginal = strFromNull(doiOrig)
	row.record.DOINormalized = strFromNull(doiNorm)
	row.record.PubmedID = strFromNull(pubmed)
	row.record.Abstract = strFromNull(abstract)
	row.record.Authors = []string{}
	if len(authorsRaw) > 0 {
		if json.Unmarshal(authorsRaw, &row.record.Authors) != nil {
			return row, ErrUnavailable
		}
	}
	return row, nil
}

func loadCorpusRecords(ctx context.Context, tx *sql.Tx, reviewID string) ([]corpusRecordRow, error) {
	frozen, err := frozenDiscoverySources(ctx, tx, reviewID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+corpusRecordColumns+` FROM corpus_records r JOIN corpus_sources s ON s.id=r.source_id WHERE s.review_id=? ORDER BY s.staging_seq,r.position`, reviewID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []corpusRecordRow{}
	for rows.Next() {
		row, err := scanCorpusRecordRow(rows)
		if err != nil {
			return nil, err
		}
		if err := frozen.bind(&row.record); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (s *Store) ListCorpusSources(ctx context.Context, actor, workspaceID, reviewID string) ([]CorpusSource, error) {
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
	rows, err := tx.QueryContext(ctx, `SELECT id,review_id,label,format,file_name,sha256,byte_size,staging_seq,discovery_run_id,created_by,created_at,parser_version FROM corpus_sources WHERE review_id=? ORDER BY staging_seq`, reviewID)
	if err != nil {
		return nil, err
	}
	sources := []CorpusSource{}
	for rows.Next() {
		var source CorpusSource
		if err = rows.Scan(&source.ID, &source.ReviewID, &source.Label, &source.Format, &source.FileName, &source.SHA256, &source.ByteSize, &source.StagingSeq, &source.DiscoveryRunID, &source.CreatedBy, &source.CreatedAt, &source.ParserVersion); err != nil {
			rows.Close()
			return nil, err
		}
		source.Records = []CorpusRecord{}
		source.Diagnostics = []CorpusDiagnostic{}
		sources = append(sources, source)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	frozen, err := frozenDiscoverySources(ctx, tx, reviewID)
	if err != nil {
		return nil, err
	}
	for i := range sources {
		recordRows, err := tx.QueryContext(ctx, `SELECT `+corpusRecordColumns+` FROM corpus_records r JOIN corpus_sources s ON s.id=r.source_id WHERE r.source_id=? ORDER BY r.position`, sources[i].ID)
		if err != nil {
			return nil, err
		}
		for recordRows.Next() {
			row, err := scanCorpusRecordRow(recordRows)
			if err != nil {
				recordRows.Close()
				return nil, err
			}
			if err := frozen.bind(&row.record); err != nil {
				recordRows.Close()
				return nil, err
			}
			sources[i].Records = append(sources[i].Records, row.record)
		}
		if err = recordRows.Err(); err != nil {
			recordRows.Close()
			return nil, err
		}
		recordRows.Close()
		sources[i].RecordCount = len(sources[i].Records)
		diagRows, err := tx.QueryContext(ctx, `SELECT line,code,message,position FROM corpus_diagnostics WHERE source_id=? ORDER BY line,rowid`, sources[i].ID)
		if err != nil {
			return nil, err
		}
		for diagRows.Next() {
			var diagnostic CorpusDiagnostic
			if err = diagRows.Scan(&diagnostic.Line, &diagnostic.Code, &diagnostic.Message, &diagnostic.Position); err != nil {
				diagRows.Close()
				return nil, err
			}
			sources[i].Diagnostics = append(sources[i].Diagnostics, diagnostic)
		}
		if err = diagRows.Err(); err != nil {
			diagRows.Close()
			return nil, err
		}
		diagRows.Close()
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return sources, nil
}

func (s *Store) PreviewCorpus(ctx context.Context, actor, workspaceID, reviewID string) (CorpusPreview, error) {
	db, err := s.draftDB(ctx, actor, workspaceID)
	if err != nil {
		return CorpusPreview{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CorpusPreview{}, err
	}
	defer tx.Rollback()
	if err = s.checkAuditChain(ctx, tx, workspaceID); err != nil {
		return CorpusPreview{}, err
	}
	protocol, _, err := corpusReviewConfirmed(ctx, tx, reviewID)
	if err != nil {
		return CorpusPreview{}, err
	}
	rows, err := loadCorpusRecords(ctx, tx, reviewID)
	if err != nil {
		return CorpusPreview{}, err
	}
	preview, baseFingerprint, err := matchCorpus(ctx, tx, reviewID, protocol, rows)
	if err != nil {
		return CorpusPreview{}, err
	}
	history, err := readDuplicateDecisions(ctx, tx, reviewID)
	if err != nil {
		return CorpusPreview{}, err
	}
	preview.PreviewDigest = decisionBoundDigest(preview.PreviewDigest, history)
	resolution, err := projectDuplicateDecisions(preview.Studies, history)
	if err != nil {
		return CorpusPreview{}, err
	}
	preview.DuplicateReview, err = assessPreview(ctx, tx, reviewID, rows, preview)
	if err != nil {
		return CorpusPreview{}, err
	}
	laterSources, err := decisionsWithLaterSources(ctx, tx, reviewID, resolution, history, preview.CorpusMatching)
	if err != nil {
		return CorpusPreview{}, err
	}
	addChangedEvidenceConflicts(&resolution, preview.DuplicateReview, history, protocol, preview.CorpusMatching, laterSources)
	addUnreviewedGroupConflicts(&resolution, preview.DuplicateReview)
	if len(resolution.Decisions) > 0 && len(resolution.Conflicts) == 0 {
		resolved, binding, err := materializeResolvedCorpus(preview, preview.DuplicateReview, resolution, baseFingerprint)
		if err != nil {
			return CorpusPreview{}, err
		}
		for i := range resolution.Groups {
			resolution.Groups[i].Resolved = binding.Groups[i].Fields
		}
		preview.Studies = resolved.Studies
		preview.StudyCount = resolved.StudyCount
	}
	preview.DecisionResolution = &resolution
	return preview, tx.Commit()
}

func (s *Store) GetCorpusSnapshot(ctx context.Context, actor, workspaceID, reviewID string) (CorpusSnapshot, error) {
	db, err := s.draftDB(ctx, actor, workspaceID)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return CorpusSnapshot{}, err
	}
	defer tx.Rollback()
	if err = s.checkAuditChain(ctx, tx, workspaceID); err != nil {
		return CorpusSnapshot{}, err
	}
	if _, _, err = corpusReviewConfirmed(ctx, tx, reviewID); err != nil {
		return CorpusSnapshot{}, err
	}
	snapshot, err := readCorpusSnapshot(ctx, tx, reviewID)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	if err = tx.Commit(); err != nil {
		return CorpusSnapshot{}, err
	}
	return snapshot, nil
}

func readCorpusSnapshot(ctx context.Context, tx *sql.Tx, reviewID string) (CorpusSnapshot, error) {
	var snapshot CorpusSnapshot
	var matching []byte
	err := tx.QueryRowContext(ctx, `SELECT id,review_id,protocol_fingerprint,protocol_version,dedup_algorithm_version,record_count,study_count,fingerprint,created_by,created_at,matching FROM corpus_snapshots WHERE review_id=?`, reviewID).
		Scan(&snapshot.ID, &snapshot.ReviewID, &snapshot.ProtocolFingerprint, &snapshot.ProtocolVersion, &snapshot.DedupAlgorithmVersion, &snapshot.RecordCount, &snapshot.StudyCount, &snapshot.Fingerprint, &snapshot.CreatedBy, &snapshot.CreatedAt, &matching)
	if errors.Is(err, sql.ErrNoRows) {
		return CorpusSnapshot{}, ErrCorpusNotAccepted
	}
	if err != nil {
		return CorpusSnapshot{}, err
	}
	if len(matching) > 0 {
		var stored struct {
			CorpusMatching
			Resolution *CorpusResolutionBinding `json:"resolution,omitempty"`
		}
		if json.Unmarshal(matching, &stored) != nil {
			return CorpusSnapshot{}, ErrUnavailable
		}
		snapshot.CorpusMatching = stored.CorpusMatching
		snapshot.Resolution = stored.Resolution
	} else if snapshot.DedupAlgorithmVersion == corpusDedupAlgorithmVersion {
		return CorpusSnapshot{}, ErrUnavailable
	}
	snapshot.Studies = []CorpusStudy{}
	studyRows, err := tx.QueryContext(ctx, `SELECT st.id,st.representative_record_id,st.display_abstract,st.abstract_from FROM corpus_studies st JOIN corpus_records rep ON rep.id=st.representative_record_id JOIN corpus_sources s ON s.id=rep.source_id WHERE st.snapshot_id=? ORDER BY s.staging_seq,rep.position`, snapshot.ID)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	for studyRows.Next() {
		var study CorpusStudy
		var abstract sql.NullString
		if err = studyRows.Scan(&study.ID, &study.RepresentativeRecordID, &abstract, &study.AbstractFrom); err != nil {
			studyRows.Close()
			return CorpusSnapshot{}, err
		}
		study.SnapshotID = snapshot.ID
		study.DisplayAbstract = strFromNull(abstract)
		study.Records = []CorpusRecord{}
		snapshot.Studies = append(snapshot.Studies, study)
	}
	if err = studyRows.Err(); err != nil {
		studyRows.Close()
		return CorpusSnapshot{}, err
	}
	studyRows.Close()
	frozen, err := frozenDiscoverySources(ctx, tx, reviewID)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	for i := range snapshot.Studies {
		memberRows, err := tx.QueryContext(ctx, `SELECT r.id,r.source_id,r.position,r.title,r.authors,r.first_author_surname,r.year,r.doi_original,r.doi_normalized,r.pubmed_id,r.abstract,s.staging_seq,m.rule FROM corpus_study_records m JOIN corpus_records r ON r.id=m.record_id JOIN corpus_sources s ON s.id=r.source_id WHERE m.study_id=? ORDER BY s.staging_seq,r.position`, snapshot.Studies[i].ID)
		if err != nil {
			return CorpusSnapshot{}, err
		}
		for memberRows.Next() {
			var record CorpusRecord
			var title, surname, doiOrig, doiNorm, pubmed, abstract sql.NullString
			var year sql.NullInt64
			var authorsRaw []byte
			var stagingSeq int
			var rule string
			if err = memberRows.Scan(&record.ID, &record.SourceID, &record.Position, &title, &authorsRaw, &surname, &year, &doiOrig, &doiNorm, &pubmed, &abstract, &stagingSeq, &rule); err != nil {
				memberRows.Close()
				return CorpusSnapshot{}, err
			}
			record.Title = strFromNull(title)
			record.FirstAuthorSurname = strFromNull(surname)
			record.Year = intFromNull(year)
			record.DOIOriginal = strFromNull(doiOrig)
			record.DOINormalized = strFromNull(doiNorm)
			record.PubmedID = strFromNull(pubmed)
			record.Abstract = strFromNull(abstract)
			record.Authors = []string{}
			if len(authorsRaw) > 0 {
				_ = json.Unmarshal(authorsRaw, &record.Authors)
			}
			if snapshot.ParserVersion != "" {
				record.OccurrenceRef = occurrenceRef(stagingSeq, record.Position)
			}
			// All members of one study share its cluster rule.
			if snapshot.Resolution != nil && len(snapshot.Studies[i].Records) > 0 && snapshot.Studies[i].Rule != rule {
				memberRows.Close()
				return CorpusSnapshot{}, ErrUnavailable
			}
			if err := frozen.bind(&record); err != nil {
				memberRows.Close()
				return CorpusSnapshot{}, err
			}
			snapshot.Studies[i].Rule = rule
			snapshot.Studies[i].Records = append(snapshot.Studies[i].Records, record)
		}
		if err = memberRows.Err(); err != nil {
			memberRows.Close()
			return CorpusSnapshot{}, err
		}
		memberRows.Close()
	}
	if err := checkResolutionMarker(ctx, tx, &snapshot); err != nil {
		return CorpusSnapshot{}, err
	}
	if snapshot.Resolution != nil {
		if err := verifyResolvedSnapshot(ctx, tx, &snapshot); err != nil {
			return CorpusSnapshot{}, err
		}
	}
	return snapshot, nil
}

// AcceptCorpus freezes the staged records for a confirmed review into the
// review's single corpus snapshot, bound to the exact approved protocol
// fingerprint. Repeating the same key and payload returns the original
// receipt; accepting again under a new key returns the existing snapshot.
func (s *Store) AcceptCorpus(ctx context.Context, actor, workspaceID, reviewID, key, previewDigest string) (CorpusSnapshot, error) {
	if actor == "" || key == "" {
		return CorpusSnapshot{}, &CorpusInvalid{Field: "idempotency_key", Message: "actor and idempotency key required"}
	}
	if previewDigest == "" {
		return CorpusSnapshot{}, &CorpusInvalid{Field: "preview_digest", Message: "Refresh the corpus preview before accepting."}
	}
	requestRaw, _ := json.Marshal(map[string]any{"review_id": reviewID, "preview_digest": previewDigest})
	requestHash := digest(requestRaw)
	db, err := s.draftDB(ctx, actor, workspaceID)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE drafts SET state=state WHERE 0`); err != nil {
		return CorpusSnapshot{}, err
	}
	if err = s.checkAuditChain(ctx, tx, workspaceID); err != nil {
		return CorpusSnapshot{}, err
	}
	var storedHash string
	var storedSnapshot sql.NullString
	var storedResponse []byte
	err = tx.QueryRowContext(ctx, `SELECT request_hash,snapshot_id,response FROM corpus_requests WHERE actor=? AND operation='accept' AND request_key=?`, actor, key).Scan(&storedHash, &storedSnapshot, &storedResponse)
	if err == nil {
		if storedHash != requestHash {
			return CorpusSnapshot{}, ErrConflict
		}
		if !storedSnapshot.Valid {
			return CorpusSnapshot{}, ErrUnavailable
		}
		snapshot, readErr := readCorpusSnapshot(ctx, tx, reviewID)
		if readErr != nil {
			return CorpusSnapshot{}, readErr
		}
		if snapshot.ID != storedSnapshot.String {
			return CorpusSnapshot{}, ErrUnavailable
		}
		return snapshot, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return CorpusSnapshot{}, err
	}

	protocol, err := readProtocol(ctx, tx, workspaceID, reviewID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			if _, _, confirmErr := corpusReviewConfirmed(ctx, tx, reviewID); confirmErr != nil {
				return CorpusSnapshot{}, confirmErr
			}
			return CorpusSnapshot{}, ErrCorpusReviewNotConfirmed
		}
		return CorpusSnapshot{}, err
	}
	rows, err := loadCorpusRecords(ctx, tx, reviewID)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	if len(rows) == 0 {
		return CorpusSnapshot{}, ErrCorpusEmpty
	}
	preview, fingerprint, err := matchCorpus(ctx, tx, reviewID, protocol.Fingerprint, rows)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	decisions, err := readDuplicateDecisions(ctx, tx, reviewID)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	if decisionBoundDigest(preview.PreviewDigest, decisions) != previewDigest {
		return CorpusSnapshot{}, ErrCorpusPreviewStale
	}
	existing, existingErr := readCorpusSnapshot(ctx, tx, reviewID)
	if existingErr != nil && !errors.Is(existingErr, ErrCorpusNotAccepted) {
		return CorpusSnapshot{}, existingErr
	}
	if existingErr == nil && existing.Resolution == nil {
		if existing.DedupAlgorithmVersion != corpusDedupAlgorithmVersion || existing.Fingerprint != fingerprint {
			return CorpusSnapshot{}, ErrCorpusAlreadyAccepted
		}
		response, err := json.Marshal(existing)
		if err != nil {
			return CorpusSnapshot{}, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_requests(actor,operation,request_key,request_hash,snapshot_id,response) VALUES(?,'accept',?,?,?,?)`, actor, key, requestHash, existing.ID, response); err != nil {
			return CorpusSnapshot{}, err
		}
		if err = tx.Commit(); err != nil {
			return CorpusSnapshot{}, err
		}
		return existing, nil
	}
	projection, err := projectDuplicateDecisions(preview.Studies, decisions)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	assessment, err := assessPreview(ctx, tx, reviewID, rows, preview)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	laterSources, err := decisionsWithLaterSources(ctx, tx, reviewID, projection, decisions, preview.CorpusMatching)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	addChangedEvidenceConflicts(&projection, assessment, decisions, protocol.Fingerprint, preview.CorpusMatching, laterSources)
	addUnreviewedGroupConflicts(&projection, assessment)
	if len(projection.Conflicts) > 0 {
		return CorpusSnapshot{}, ErrCorpusDecisionUnapplied
	}
	var binding *CorpusResolutionBinding
	if len(projection.Decisions) > 0 {
		resolved, value, err := materializeResolvedCorpus(preview, assessment, projection, fingerprint)
		if err != nil {
			return CorpusSnapshot{}, err
		}
		preview = resolved
		fingerprint, err = resolutionFingerprint(value)
		if err != nil {
			return CorpusSnapshot{}, err
		}
		binding = &value
	}

	algorithm := corpusDedupAlgorithmVersion
	if binding != nil {
		algorithm = resolvedCorpusVersion
	}
	if existingErr == nil {
		if existing.DedupAlgorithmVersion != algorithm || existing.Fingerprint != fingerprint {
			return CorpusSnapshot{}, ErrCorpusAlreadyAccepted
		}
		response, err := json.Marshal(existing)
		if err != nil {
			return CorpusSnapshot{}, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_requests(actor,operation,request_key,request_hash,snapshot_id,response) VALUES(?,'accept',?,?,?,?)`, actor, key, requestHash, existing.ID, response); err != nil {
			return CorpusSnapshot{}, err
		}
		if err = tx.Commit(); err != nil {
			return CorpusSnapshot{}, err
		}
		return existing, nil
	}
	if !errors.Is(existingErr, ErrCorpusNotAccepted) {
		return CorpusSnapshot{}, existingErr
	}
	matching, err := json.Marshal(struct {
		CorpusMatching
		Resolution *CorpusResolutionBinding `json:"resolution,omitempty"`
	}{preview.CorpusMatching, binding})
	if err != nil {
		return CorpusSnapshot{}, err
	}
	snapshotID, err := newID("SNP-")
	if err != nil {
		return CorpusSnapshot{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_snapshots(id,review_id,protocol_fingerprint,protocol_version,dedup_algorithm_version,record_count,study_count,fingerprint,created_by,created_at,matching) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		snapshotID, reviewID, protocol.Fingerprint, protocol.Confirmation.ProtocolVersion, algorithm, len(rows), preview.StudyCount, fingerprint, actor, now, matching); err != nil {
		return CorpusSnapshot{}, err
	}
	snapshot := CorpusSnapshot{
		CorpusMatching: preview.CorpusMatching, Resolution: binding,
		ID: snapshotID, ReviewID: reviewID, ProtocolFingerprint: protocol.Fingerprint,
		ProtocolVersion: protocol.Confirmation.ProtocolVersion, DedupAlgorithmVersion: algorithm,
		RecordCount: len(rows), StudyCount: preview.StudyCount, Fingerprint: fingerprint,
		CreatedBy: actor, CreatedAt: now, Studies: []CorpusStudy{},
	}
	for _, study := range preview.Studies {
		var studyID string
		if binding != nil {
			refs := make([]string, 0, len(study.Records))
			for _, record := range study.Records {
				refs = append(refs, record.OccurrenceRef)
			}
			sort.Strings(refs)
			studyID = resolvedStudyID(reviewID, fingerprint, refs)
		} else {
			studyID, err = newID("STY-")
			if err != nil {
				return CorpusSnapshot{}, err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_studies(id,snapshot_id,representative_record_id,display_abstract,abstract_from) VALUES(?,?,?,?,?)`,
			studyID, snapshotID, study.RepresentativeRecordID, nullString(study.DisplayAbstract), study.AbstractFrom); err != nil {
			return CorpusSnapshot{}, err
		}
		study.ID, study.SnapshotID = studyID, snapshotID
		for _, member := range study.Records {
			if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_study_records(snapshot_id,study_id,record_id,rule) VALUES(?,?,?,?)`, snapshotID, studyID, member.ID, study.Rule); err != nil {
				return CorpusSnapshot{}, err
			}
		}
		snapshot.Studies = append(snapshot.Studies, study)
	}
	if err = appendWorkspaceAudit(ctx, tx, workspaceID, actor, "corpus_snapshot", snapshotID, "corpus_accept", map[string]any{
		"review_id": reviewID, "protocol_fingerprint": protocol.Fingerprint, "protocol_version": protocol.Confirmation.ProtocolVersion, "snapshot_created_at": now,
		"dedup_algorithm_version": algorithm,
		"parser_version":          corpusParserVersion, "max_candidates": preview.MaxCandidates,
		"candidate_count": len(preview.Candidates), "candidates_truncated": preview.CandidatesTruncated,
		"record_count": len(rows), "study_count": preview.StudyCount, "fingerprint": fingerprint,
	}); err != nil {
		return CorpusSnapshot{}, err
	}
	response, err := json.Marshal(snapshot)
	if err != nil {
		return CorpusSnapshot{}, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO corpus_requests(actor,operation,request_key,request_hash,snapshot_id,response) VALUES(?,'accept',?,?,?,?)`, actor, key, requestHash, snapshotID, response); err != nil {
		return CorpusSnapshot{}, err
	}
	if err = tx.Commit(); err != nil {
		return CorpusSnapshot{}, err
	}
	return snapshot, nil
}
