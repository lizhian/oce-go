package api

import (
	"net/http"

	"github.com/lizhian/oce-go/internal/store"
)

func (s server) missing(r *http.Request) (any, error) {
	var in struct {
		Names []string `json:"mem_object_names"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	u, p, err := s.e.DB.Missing(r.Context(), in.Names)
	return object{"unknown_memory_names": u, "nonindexed_blob_names": p}, err
}
func (s server) upload(r *http.Request) (any, error) {
	var in struct {
		Blobs []struct {
			Path    *string `json:"path"`
			Content *string `json:"content"`
		} `json:"blobs"`
		Checkpoint string `json:"checkpoint_id"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	files := make([]store.Upload, len(in.Blobs))
	var issues []object
	for i, b := range in.Blobs {
		problem := func(field, typ, msg string, input any) object {
			return object{"type": typ, "msg": msg, "loc": []any{"body", "blobs", i, field}, "input": input}
		}
		// Do not echo source text in validation failures.
		meta := object{}
		if b.Path != nil {
			meta["path"] = *b.Path
		}
		if b.Content == nil {
			issues = append(issues, problem("content", "missing", "Field required", meta))
		}
		if b.Path == nil {
			issues = append(issues, problem("path", "missing", "Field required", meta))
		} else if *b.Path == "" {
			issue := problem("path", "string_too_short", "String should have at least 1 character", "")
			issue["ctx"] = object{"min_length": 1}
			issues = append(issues, issue)
		}
		if b.Path != nil && b.Content != nil {
			files[i] = store.Upload{Path: *b.Path, Content: *b.Content}
		}
	}
	if len(issues) > 0 {
		return nil, &responseError{422, issues}
	}
	names, err := s.e.Upload(r.Context(), files, in.Checkpoint)
	return object{"blob_names": names}, err
}

type scopeRequest struct {
	Blobs store.Scope `json:"blobs"`
}

func (s server) checkpoint(r *http.Request) (any, error) {
	var in struct {
		scopeRequest
		Workspace *store.WorkspaceLabel `json:"workspace"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Workspace != nil {
		if err := validateWorkspace(in.Workspace); err != nil {
			return nil, err
		}
		in.Blobs.Workspace = in.Workspace
	}
	token, err := s.e.DB.Checkpoint(r.Context(), in.Blobs)
	return object{"new_checkpoint_id": token}, err
}
func (s server) status(r *http.Request) (any, error) {
	var in scopeRequest
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	u, p, err := s.e.DB.Missing(r.Context(), in.Blobs.Added)
	if err != nil {
		return nil, err
	}
	absent, err := s.e.DB.MissingCheckpoint(r.Context(), in.Blobs.Checkpoint)
	return object{"unknown_blob_names": u, "nonindexed_blob_names": p, "checkpoint_not_found": absent}, err
}
func (s server) retrieve(r *http.Request) (any, error) {
	var in struct {
		scopeRequest
		Query   *string `json:"information_request"`
		History []any   `json:"chat_history"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Query == nil {
		return nil, validation("missing", "Field required", "body", "information_request")
	}
	if *in.Query == "" {
		return nil, validation("string_too_short", "String should have at least 1 character", "body", "information_request")
	}
	return s.e.Retrieve(r.Context(), *in.Query, in.Blobs)
}
