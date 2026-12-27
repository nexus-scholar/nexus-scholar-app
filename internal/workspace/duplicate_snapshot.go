package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
)

const resolvedCorpusVersion = "nexus-corpus-resolution-v1"

type ResolvedStudyFields struct {
	DecisionID      string            `json:"decision_id"`
	Sources         map[string]string `json:"sources"`
	ExplicitFields  []string          `json:"explicit_fields"`
	Title           *string           `json:"title,omitempty"`
	Authors         []string          `json:"authors"`
	Year            *int              `json:"year,omitempty"`
	Abstract        *string           `json:"abstract,omitempty"`
	Venue           *string           `json:"venue,omitempty"`
	PublicationType *string           `json:"publication_type,omitempty"`
}

type ResolvedCorpusGroup struct {
	Members         []string             `json:"members"`
	RecordDigests   map[string]string    `json:"record_digests"`
	Representative  string               `json:"representative"`
	Fields          *ResolvedStudyFields `json:"fields,omitempty"`
	DisplayAbstract *string              `json:"display_abstract,omitempty"`
	AbstractFrom    string               `json:"abstract_from,omitempty"`
	Rule            string               `json:"rule"`
}

type ResolvedSourceBinding struct {
	StagingSeq     int    `json:"staging_seq"`
	ParserVersion  string `json:"parser_version"`
	DiscoveryRunID string `json:"discovery_run_id,omitempty"`
	ID             string `json:"id"`
	Label          string `json:"label"`
	FileName       string `json:"file_name"`
	Format         string `json:"format"`
	SHA256         string `json:"sha256"`
}

type CorpusResolutionBinding struct {
	Sources         []ResolvedSourceBinding `json:"sources"`
	Version         string                  `json:"version"`
	BaseFingerprint string                  `json:"base_fingerprint"`
	MatchingDigest  string                  `json:"matching_digest"`
	Groups          []ResolvedCorpusGroup   `json:"groups"`
}

func resolutionFingerprint(binding CorpusResolutionBinding) (string, error) {
	raw, err := json.Marshal(binding)
	if err != nil {
		return "", err
	}
	return "sha256:" + digest(raw), nil
}

func materializeResolvedCorpus(preview CorpusPreview, assessment *DuplicateReviewPreview, projection DecisionResolutionPreview, baseFingerprint string) (CorpusPreview, CorpusResolutionBinding, error) {
	if len(projection.Conflicts) > 0 {
		return CorpusPreview{}, CorpusResolutionBinding{}, ErrCorpusDecisionUnapplied
	}
	byRef := map[string]CorpusRecord{}
	for _, study := range preview.Studies {
		for _, record := range study.Records {
			byRef[record.OccurrenceRef] = record
		}
	}
	evidence := map[string]DuplicateOccurrenceEvidence{}
	for _, item := range assessment.Occurrences {
		evidence[item.Ref] = item
	}
	decisions := map[string]DecisionPreviewDecision{}
	for _, decision := range projection.Decisions {
		decisions[decision.ID] = decision
	}
	original := map[string]CorpusStudy{}
	for _, study := range preview.Studies {
		refs := make([]string, 0, len(study.Records))
		for _, record := range study.Records {
			refs = append(refs, record.OccurrenceRef)
		}
		sort.Strings(refs)
		raw, _ := json.Marshal(refs)
		original[string(raw)] = study
	}
	result := preview
	result.Studies = []CorpusStudy{}
	matchingRaw, err := json.Marshal(preview.CorpusMatching)
	if err != nil {
		return CorpusPreview{}, CorpusResolutionBinding{}, err
	}
	binding := CorpusResolutionBinding{Version: resolvedCorpusVersion, BaseFingerprint: baseFingerprint, MatchingDigest: "sha256:" + digest(matchingRaw), Groups: []ResolvedCorpusGroup{}}
	binding.Sources = append([]ResolvedSourceBinding{}, assessment.SourceBindings...)
	sort.Slice(binding.Sources, func(i, j int) bool { return binding.Sources[i].ID < binding.Sources[j].ID })
	for _, group := range projection.Groups {
		if len(group.Members) == 0 {
			return CorpusPreview{}, CorpusResolutionBinding{}, ErrUnavailable
		}
		members := append([]string(nil), group.Members...)
		sort.Strings(members)
		entry := ResolvedCorpusGroup{Members: members, RecordDigests: map[string]string{}}
		for _, ref := range members {
			record, ok := byRef[ref]
			if !ok {
				return CorpusPreview{}, CorpusResolutionBinding{}, ErrUnavailable
			}
			raw, err := json.Marshal(record)
			if err != nil {
				return CorpusPreview{}, CorpusResolutionBinding{}, err
			}
			entry.RecordDigests[ref] = "sha256:" + digest(raw)
		}
		raw, _ := json.Marshal(members)
		if group.DecisionID == "" {
			study, ok := original[string(raw)]
			if !ok {
				return CorpusPreview{}, CorpusResolutionBinding{}, ErrUnavailable
			}
			for _, record := range study.Records {
				if record.ID == study.RepresentativeRecordID {
					entry.Representative = record.OccurrenceRef
					break
				}
			}
			if entry.Representative == "" {
				return CorpusPreview{}, CorpusResolutionBinding{}, ErrUnavailable
			}
			entry.DisplayAbstract = study.DisplayAbstract
			entry.AbstractFrom = study.AbstractFrom
			entry.Rule = study.Rule
			result.Studies = append(result.Studies, study)
			binding.Groups = append(binding.Groups, entry)
			continue
		}
		decision, ok := decisions[group.DecisionID]
		if !ok {
			return CorpusPreview{}, CorpusResolutionBinding{}, ErrUnavailable
		}
		representative := group.Representative
		if decision.Action == "keep_separate" && len(members) == 1 {
			representative = members[0]
		}
		if representative == "" || !containsString(members, representative) {
			return CorpusPreview{}, CorpusResolutionBinding{}, ErrUnavailable
		}
		entry.Representative = representative
		fields := &ResolvedStudyFields{DecisionID: decision.ID, Sources: map[string]string{}, ExplicitFields: []string{}, Authors: []string{}}
		for _, field := range []string{"title", "authors", "year", "abstract", "venue", "publication_type"} {
			ref := representative
			if explicit, ok := decision.FieldSources[field]; ok {
				ref = explicit
				fields.ExplicitFields = append(fields.ExplicitFields, field)
			}
			item, ok := evidence[ref]
			if !ok || !containsString(members, ref) {
				return CorpusPreview{}, CorpusResolutionBinding{}, ErrUnavailable
			}
			fields.Sources[field] = ref
			if _, explicit := decision.FieldSources[field]; explicit && !duplicateFieldPresent(field, item) {
				return CorpusPreview{}, CorpusResolutionBinding{}, ErrCorpusDecisionUnapplied
			}
			if !duplicateFieldPresent(field, item) {
				continue
			}
			switch field {
			case "title":
				fields.Title = corpusText(item.Record.Title)
			case "authors":
				fields.Authors = append([]string{}, item.Record.Authors...)
			case "year":
				fields.Year = item.Record.Year
			case "abstract":
				fields.Abstract = corpusText(item.Record.Abstract)
			case "venue":
				fields.Venue = corpusText(item.AvailableFields[field])
			case "publication_type":
				fields.PublicationType = corpusText(item.AvailableFields[field])
			}
		}
		sort.Strings(fields.ExplicitFields)
		entry.Fields = fields
		record, ok := byRef[representative]
		if !ok {
			return CorpusPreview{}, CorpusResolutionBinding{}, ErrUnavailable
		}
		rule := "researcher_decision"
		if decision.Action == "keep_separate" {
			rule = "researcher_keep_separate"
		}
		study := CorpusStudy{RepresentativeRecordID: record.ID, DisplayAbstract: fields.Abstract, Rule: rule, Records: []CorpusRecord{}, ResolvedFields: fields}
		if fields.Abstract != nil {
			study.AbstractFrom = fields.Sources["abstract"]
		}
		for _, ref := range members {
			record, ok := byRef[ref]
			if !ok {
				return CorpusPreview{}, CorpusResolutionBinding{}, ErrUnavailable
			}
			study.Records = append(study.Records, record)
		}
		entry.DisplayAbstract = study.DisplayAbstract
		entry.AbstractFrom = study.AbstractFrom
		entry.Rule = study.Rule
		result.Studies = append(result.Studies, study)
		binding.Groups = append(binding.Groups, entry)
	}
	result.StudyCount = len(result.Studies)
	return result, binding, nil
}

func resolvedStudyID(reviewID, fingerprint string, members []string) string {
	raw, _ := json.Marshal([]any{resolvedCorpusVersion, reviewID, fingerprint, members})
	return "STY-" + digest(raw)[:32]
}

func checkResolutionMarker(ctx context.Context, tx *sql.Tx, snapshot *CorpusSnapshot) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT envelope FROM audit_events WHERE encoding='contract-v1' AND json_extract(CAST(envelope AS TEXT),'$.action')='corpus_accept' AND json_extract(CAST(envelope AS TEXT),'$.object_id')=?`, snapshot.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		if snapshot.Resolution != nil || snapshot.DedupAlgorithmVersion == resolvedCorpusVersion {
			return ErrUnavailable
		}
		return nil
	}
	if err != nil {
		return err
	}
	var event struct {
		Payload struct {
			Algorithm string `json:"dedup_algorithm_version"`
		} `json:"payload"`
	}
	if json.Unmarshal(raw, &event) != nil {
		return ErrUnavailable
	}
	if event.Payload.Algorithm == resolvedCorpusVersion || snapshot.DedupAlgorithmVersion == resolvedCorpusVersion || snapshot.Resolution != nil {
		if event.Payload.Algorithm != resolvedCorpusVersion || snapshot.DedupAlgorithmVersion != resolvedCorpusVersion || snapshot.Resolution == nil {
			return ErrUnavailable
		}
	}
	return nil
}

func verifyResolvedSnapshot(ctx context.Context, tx *sql.Tx, snapshot *CorpusSnapshot) error {
	binding := snapshot.Resolution
	if binding == nil || binding.Version != resolvedCorpusVersion || len(binding.Groups) != len(snapshot.Studies) || snapshot.StudyCount != len(snapshot.Studies) {
		return ErrUnavailable
	}
	matchingRaw, err := json.Marshal(snapshot.CorpusMatching)
	if err != nil || binding.MatchingDigest != "sha256:"+digest(matchingRaw) {
		return ErrUnavailable
	}
	fingerprint, err := resolutionFingerprint(*binding)
	if err != nil || fingerprint != snapshot.Fingerprint {
		return ErrUnavailable
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT envelope FROM audit_events WHERE encoding='contract-v1' AND json_extract(CAST(envelope AS TEXT),'$.action')='corpus_accept' AND json_extract(CAST(envelope AS TEXT),'$.object_id')=?`, snapshot.ID).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnavailable
		}
		return err
	}
	var event struct {
		ActorID     string `json:"actor_id"`
		WorkspaceID string `json:"workspace_id"`
		Payload     struct {
			ProtocolVersion     int    `json:"protocol_version"`
			SnapshotCreatedAt   string `json:"snapshot_created_at"`
			RecordCount         int    `json:"record_count"`
			StudyCount          int    `json:"study_count"`
			ReviewID            string `json:"review_id"`
			Fingerprint         string `json:"fingerprint"`
			ProtocolFingerprint string `json:"protocol_fingerprint"`
		} `json:"payload"`
	}
	if json.Unmarshal(raw, &event) != nil || event.Payload.ReviewID != snapshot.ReviewID || event.Payload.Fingerprint != snapshot.Fingerprint || event.Payload.ProtocolFingerprint != snapshot.ProtocolFingerprint || event.Payload.ProtocolVersion != snapshot.ProtocolVersion || event.Payload.SnapshotCreatedAt != snapshot.CreatedAt || event.ActorID != snapshot.CreatedBy || event.Payload.RecordCount != snapshot.RecordCount || event.Payload.StudyCount != snapshot.StudyCount {
		return ErrUnavailable
	}
	protocol, err := readProtocol(ctx, tx, event.WorkspaceID, snapshot.ReviewID)
	if err != nil || protocol.Fingerprint != snapshot.ProtocolFingerprint || protocol.Confirmation.ProtocolVersion != snapshot.ProtocolVersion {
		return ErrUnavailable
	}
	recordCount := 0
	for _, study := range snapshot.Studies {
		recordCount += len(study.Records)
	}
	if recordCount != snapshot.RecordCount {
		return ErrUnavailable
	}
	for _, source := range binding.Sources {
		var label, name, format, sha, parser, run string
		var seq int
		var bytes []byte
		err = tx.QueryRowContext(ctx, `SELECT label,file_name,format,sha256,original_bytes,staging_seq,parser_version,discovery_run_id FROM corpus_sources WHERE id=? AND review_id=?`, source.ID, snapshot.ReviewID).Scan(&label, &name, &format, &sha, &bytes, &seq, &parser, &run)
		if err != nil || seq != source.StagingSeq || parser != source.ParserVersion || run != source.DiscoveryRunID || label != source.Label || name != source.FileName || format != source.Format || sha != source.SHA256 || digest(bytes) != source.SHA256 {
			return ErrUnavailable
		}
	}
	groups := map[string]ResolvedCorpusGroup{}
	for _, group := range binding.Groups {
		key, _ := json.Marshal(group.Members)
		if _, ok := groups[string(key)]; ok {
			return ErrUnavailable
		}
		groups[string(key)] = group
	}
	for i := range snapshot.Studies {
		study := &snapshot.Studies[i]
		refs := make([]string, 0, len(study.Records))
		var rep string
		for _, record := range study.Records {
			refs = append(refs, record.OccurrenceRef)
			if record.ID == study.RepresentativeRecordID {
				rep = record.OccurrenceRef
			}
		}
		sort.Strings(refs)
		key, _ := json.Marshal(refs)
		group, ok := groups[string(key)]
		if !ok || rep != group.Representative || study.ID != resolvedStudyID(snapshot.ReviewID, snapshot.Fingerprint, refs) || !reflect.DeepEqual(study.DisplayAbstract, group.DisplayAbstract) || study.AbstractFrom != group.AbstractFrom || study.Rule != group.Rule {
			return ErrUnavailable
		}
		if len(group.RecordDigests) != len(study.Records) {
			return ErrUnavailable
		}
		for _, record := range study.Records {
			raw, err := json.Marshal(record)
			if err != nil || group.RecordDigests[record.OccurrenceRef] != "sha256:"+digest(raw) {
				return ErrUnavailable
			}
		}
		study.ResolvedFields = group.Fields
		delete(groups, string(key))
	}
	if len(groups) != 0 {
		return ErrUnavailable
	}
	sort.Slice(snapshot.Studies, func(i, j int) bool {
		return snapshot.Studies[i].Records[0].OccurrenceRef < snapshot.Studies[j].Records[0].OccurrenceRef
	})
	return nil
}
