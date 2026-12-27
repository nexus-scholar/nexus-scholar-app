package researchworkspaces

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"app/internal/localauth"
	"app/internal/workspace"
	"go.laravel.com/web"
)

// duplicateBatchJSON rejects duplicate keys at every object depth and unknown
// fields, so two source selections cannot be silently collapsed by decoding.
func duplicateBatchJSON(body []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	var value func() error
	value = func() error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		if token == nil {
			return errors.New("null")
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return errors.New("duplicate key")
				}
				seen[name] = true
				if err = value(); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim('}') {
				return errors.New("object")
			}
			return nil
		case '[':
			for decoder.More() {
				if err = value(); err != nil {
					return err
				}
			}
			end, err := decoder.Token()
			if err != nil || end != json.Delim(']') {
				return errors.New("array")
			}
			return nil
		default:
			return errors.New("invalid delimiter")
		}
	}
	if err := value(); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("trailing value")
	}
	strict := json.NewDecoder(bytes.NewReader(body))
	strict.DisallowUnknownFields()
	return strict.Decode(target)
}
func (h Handler) previewDuplicateBatch(r *web.Request) *web.Response {
	actor := localauth.Actor(r)
	if actor == "" {
		return problem(http.StatusUnauthorized, "SESSION_REQUIRED", "", "A local session is required.")
	}
	result, err := h.Store.PreviewDuplicateBatch(r, actor, r.PathValue("workspace"), r.PathValue("review"))
	if err != nil {
		return corpusError(err)
	}
	return response(result)
}
func (h Handler) listDuplicateBatches(r *web.Request) *web.Response {
	actor := localauth.Actor(r)
	if actor == "" {
		return problem(http.StatusUnauthorized, "SESSION_REQUIRED", "", "A local session is required.")
	}
	result, err := h.Store.ListDuplicateBatches(r, actor, r.PathValue("workspace"), r.PathValue("review"))
	if err != nil {
		return corpusError(err)
	}
	return response(map[string]any{"items": result})
}
func (h Handler) createDuplicateBatch(r *web.Request) *web.Response {
	actor := localauth.Actor(r)
	if actor == "" {
		return problem(http.StatusUnauthorized, "SESSION_REQUIRED", "", "A local session is required.")
	}
	key, failure := assistanceKey(r)
	if failure != nil {
		return failure
	}
	body, failure := commandBody(r)
	if failure != nil {
		return failure
	}
	var input workspace.DuplicateBatchInput
	if duplicateBatchJSON(body, &input) != nil {
		return problem(http.StatusBadRequest, "INVALID_REQUEST", "", "Send a valid batch request.")
	}
	result, err := h.Store.RecordDuplicateBatch(r, actor, r.PathValue("workspace"), r.PathValue("review"), key, input)
	if err != nil {
		return corpusError(err)
	}
	return response(result).WithStatus(http.StatusCreated)
}
func (h Handler) undoDuplicateBatch(r *web.Request) *web.Response {
	actor := localauth.Actor(r)
	if actor == "" {
		return problem(http.StatusUnauthorized, "SESSION_REQUIRED", "", "A local session is required.")
	}
	key, failure := assistanceKey(r)
	if failure != nil {
		return failure
	}
	body, failure := commandBody(r)
	if failure != nil {
		return failure
	}
	var input workspace.DuplicateBatchUndoInput
	if duplicateBatchJSON(body, &input) != nil {
		return problem(http.StatusBadRequest, "INVALID_REQUEST", "", "Send a valid batch undo request.")
	}
	result, err := h.Store.UndoDuplicateBatch(r, actor, r.PathValue("workspace"), r.PathValue("review"), r.PathValue("batch"), key, input)
	if err != nil {
		return corpusError(err)
	}
	return response(result).WithStatus(http.StatusCreated)
}
