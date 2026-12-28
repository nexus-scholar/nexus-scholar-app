package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nexus-scholar/scholar-corpus/corpus"
)

const corpusParserVersion = "github.com/nexus-scholar/scholar-corpus@v0.2.0"

var ErrCorpusParser = errors.New("incompatible staged corpus parser")

type CorpusCandidate struct {
	Left      string           `json:"left"`
	Right     string           `json:"right"`
	Evidence  []CorpusEvidence `json:"evidence"`
	Conflicts []string         `json:"conflicts"`
}

type CorpusEvidence struct {
	Rule        string `json:"rule"`
	Identifier  string `json:"identifier,omitempty"`
	Title       string `json:"title,omitempty"`
	FirstAuthor string `json:"first_author,omitempty"`
	YearDelta   int    `json:"year_delta"`
}

func candidateEvidence(candidates []corpus.Candidate) []CorpusCandidate {
	out := make([]CorpusCandidate, len(candidates))
	for i, c := range candidates {
		entry := CorpusCandidate{Left: c.Left, Right: c.Right, Conflicts: append([]string{}, c.Conflicts...)}
		for _, e := range c.Evidence {
			entry.Evidence = append(entry.Evidence, CorpusEvidence(e))
		}
		out[i] = entry
	}
	return out
}

type CorpusMatching struct {
	ParserVersion       string            `json:"parser_version"`
	MatchProfile        string            `json:"match_profile"`
	MaxCandidates       int               `json:"max_candidates"`
	Candidates          []CorpusCandidate `json:"candidates"`
	CandidatesTruncated bool              `json:"candidates_truncated"`
}

// Match orders refs lexically. Preserve numeric import order even for
// identical files and positions above nine.
func occurrenceRef(seq, position int) string {
	return fmt.Sprintf("%020d:%020d", seq, position)
}

func corpusText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Singular identifier fields are for display only. Matching uses every identifier.
func projectRecord(r corpus.Record, seq int) CorpusRecord {
	record := CorpusRecord{OccurrenceRef: occurrenceRef(seq, r.Position), Position: r.Position, Title: corpusText(r.Title), Authors: append([]string{}, r.Authors...), Year: r.Year, Abstract: corpusText(r.Abstract)}
	if len(r.Authors) > 0 {
		name, _, _ := strings.Cut(r.Authors[0], ",")
		record.FirstAuthorSurname = corpusText(strings.TrimSpace(name))
	}
	for _, id := range r.Identifiers {
		switch id.Kind {
		case corpus.IdentifierDOI:
			if record.DOIOriginal == nil {
				record.DOIOriginal = corpusText(id.Value)
				record.DOINormalized = corpusText(corpus.NormalizeDOI(id.Value))
			}
		case corpus.IdentifierPMID:
			if record.PubmedID == nil {
				record.PubmedID = corpusText(id.Value)
			}
		}
	}
	return record
}

func checkCorpusParser(ctx context.Context, tx *sql.Tx, reviewID string) error {
	var mismatch bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM corpus_sources WHERE review_id=? AND (parser_version<>? OR (discovery_run_id<>'' AND format<>'discovery')))`, reviewID, corpusParserVersion).Scan(&mismatch); err != nil {
		return err
	}
	if mismatch {
		return ErrCorpusParser
	}
	return nil
}

func matchCorpus(ctx context.Context, tx *sql.Tx, reviewID, protocol string, rows []corpusRecordRow) (CorpusPreview, string, error) {
	if err := checkCorpusParser(ctx, tx, reviewID); err != nil {
		return CorpusPreview{}, "", err
	}
	sources, err := tx.QueryContext(ctx, `SELECT staging_seq,file_name,format,sha256 FROM corpus_sources WHERE review_id=? ORDER BY staging_seq`, reviewID)
	if err != nil {
		return CorpusPreview{}, "", err
	}
	defer sources.Close()
	var manifest [][]any
	for sources.Next() {
		var seq int
		var name, format, sha string
		if err := sources.Scan(&seq, &name, &format, &sha); err != nil {
			return CorpusPreview{}, "", err
		}
		manifest = append(manifest, []any{seq, name, format, sha})
	}
	if err := sources.Err(); err != nil {
		return CorpusPreview{}, "", err
	}

	inputs := make([]corpus.MatchRecord, len(rows))
	records := make(map[string]CorpusRecord, len(rows))
	for i, row := range rows {
		r := row.record
		if r.OccurrenceRef == "" {
			return CorpusPreview{}, "", ErrUnavailable
		}
		records[r.OccurrenceRef] = r
		inputs[i] = corpus.MatchRecord{Ref: r.OccurrenceRef, Record: corpus.Record{
			Position: r.Position, Title: strPtrValue(r.Title), Authors: r.Authors, Year: r.Year, Identifiers: row.identifiers, Abstract: strPtrValue(r.Abstract),
		}}
	}
	result, err := corpus.Match(inputs, corpus.MatchOptions{MaxCandidates: corpus.DefaultMaxCandidates})
	if err != nil {
		return CorpusPreview{}, "", err
	}
	advisories, err := corpus.AssessDOIGroupTitles(inputs, result)
	if err != nil {
		return CorpusPreview{}, "", err
	}
	preview := CorpusPreview{
		TitleAdvisories: advisories,
		CorpusMatching: CorpusMatching{
			ParserVersion: corpusParserVersion, MatchProfile: result.Profile, MaxCandidates: corpus.DefaultMaxCandidates,
			Candidates: candidateEvidence(result.Candidates), CandidatesTruncated: result.CandidatesTruncated,
		},
		RecordCount: len(rows), StudyCount: len(result.Groups), Studies: []CorpusStudy{},
	}
	for _, group := range result.Groups {
		study := CorpusStudy{
			RepresentativeRecordID: records[group.Representative].ID,
			DisplayAbstract:        corpusText(group.DisplayAbstract), AbstractFrom: group.AbstractFrom, Rule: group.Rule,
		}
		for _, ref := range group.Members {
			study.Records = append(study.Records, records[ref])
		}
		preview.Studies = append(preview.Studies, study)
	}
	// The fingerprint excludes allocated row IDs. The preview also binds the
	// particular review and the exact record IDs shown before acceptance.
	raw, err := json.Marshal([]any{"nexus-corpus-v1", protocol, manifest, preview.CorpusMatching, result.Groups})
	if err != nil {
		return CorpusPreview{}, "", err
	}
	fingerprint := "sha256:" + digest(raw)
	raw, err = json.Marshal([]any{reviewID, fingerprint, preview.Studies})
	if err != nil {
		return CorpusPreview{}, "", err
	}
	preview.PreviewDigest = "sha256:" + digest(raw)
	return preview, fingerprint, nil
}
