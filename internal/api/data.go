package api

import (
	"github.com/lizhian/oce-go/internal/store"
	"net/http"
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
	for i, b := range in.Blobs {
		if b.Path == nil {
			return nil, validation("missing", "Field required", "body", "blobs", i, "path")
		}
		if *b.Path == "" {
			return nil, validation("string_too_short", "String should have at least 1 character", "body", "blobs", i, "path")
		}
		if b.Content == nil {
			return nil, validation("missing", "Field required", "body", "blobs", i, "content")
		}
		files[i] = store.Upload{Path: *b.Path, Content: *b.Content}
	}
	names, err := s.e.Upload(r.Context(), files, in.Checkpoint)
	return object{"blob_names": names}, err
}

type scopeRequest struct {
	Blobs store.Scope `json:"blobs"`
}

func (s server) checkpoint(r *http.Request) (any, error) {
	var in scopeRequest
	if err := decode(r, &in); err != nil {
		return nil, err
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
