package api

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/retrieval"
)

func (s server) retrievalDebugInfo(r *http.Request) (any, error) {
	workspaces, err := s.e.DB.Workspaces(r.Context(), s.e.ActiveID())
	if err != nil {
		return nil, err
	}
	state := s.e.State()
	cfg := state.Models.Cfg
	blocked := ""
	if state.Blocked != nil {
		blocked = state.Blocked.Error()
	}
	return object{
		"workspaces": workspaces,
		"config": object{
			"default_top_k":                 cfg.Search.DefaultTopK,
			"final_select_k":                cfg.Search.FinalSelectK,
			"vector_threshold":              cfg.Search.VectorThreshold,
			"confidence_floor":              cfg.Search.ConfidenceFloor,
			"rerank_enabled":                cfg.Rerank.Enabled,
			"llm_rerank_enabled":            cfg.LLM.RerankEnabled,
			"query_rewrite_enabled":         cfg.Search.QueryRewriteEnabled,
			"path_index_enabled":            cfg.Search.PathIndexEnabled,
			"intent_classification_enabled": cfg.Search.IntentClassificationEnabled,
			"embed_model":                   cfg.Embed.Model,
			"rerank_model":                  cfg.Rerank.Model,
			"blocked":                       blocked,
		},
	}, nil
}

func (s server) retrievalDebugRun(r *http.Request) (any, error) {
	var in struct {
		Query           string   `json:"query"`
		Chain           string   `json:"chain"`
		DefaultTopK     *int     `json:"default_top_k"`
		FinalSelectK    *int     `json:"final_select_k"`
		VectorThreshold *float64 `json:"vector_threshold"`
		ConfidenceFloor *float64 `json:"confidence_floor"`
		SkipRerank      bool     `json:"skip_rerank"`
		SkipPathBoost   bool     `json:"skip_path_boost"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return nil, validation("string_too_short", "查询内容不能为空", "body", "query")
	}
	if utf8.RuneCountInString(query) > 16384 {
		return nil, validation("string_too_long", "查询内容过长", "body", "query")
	}
	if in.DefaultTopK != nil && (*in.DefaultTopK < 1 || *in.DefaultTopK > 200) {
		return nil, validation("value_error", "default_top_k 必须在 1 到 200 之间", "body", "default_top_k")
	}
	if in.FinalSelectK != nil && (*in.FinalSelectK < 1 || *in.FinalSelectK > 50) {
		return nil, validation("value_error", "final_select_k 必须在 1 到 50 之间", "body", "final_select_k")
	}
	if in.VectorThreshold != nil && (math.IsNaN(*in.VectorThreshold) || math.IsInf(*in.VectorThreshold, 0) || *in.VectorThreshold < 0 || *in.VectorThreshold > 1) {
		return nil, validation("value_error", "vector_threshold 必须在 0 到 1 之间", "body", "vector_threshold")
	}
	if in.ConfidenceFloor != nil && (math.IsNaN(*in.ConfidenceFloor) || math.IsInf(*in.ConfidenceFloor, 0) || *in.ConfidenceFloor < 0 || *in.ConfidenceFloor > 1) {
		return nil, validation("value_error", "confidence_floor 必须在 0 到 1 之间", "body", "confidence_floor")
	}
	res, err := s.e.DebugRetrieve(r.Context(), query, strings.TrimSpace(in.Chain), retrieval.DebugOptions{
		DefaultTopK:     in.DefaultTopK,
		FinalSelectK:    in.FinalSelectK,
		VectorThreshold: in.VectorThreshold,
		ConfidenceFloor: in.ConfidenceFloor,
		SkipRerank:      in.SkipRerank,
		SkipPathBoost:   in.SkipPathBoost,
	})
	var up *models.UpstreamError
	if errors.As(err, &up) {
		return nil, &responseError{http.StatusBadGateway, "模型服务调用失败：" + up.Error()}
	}
	return res, err
}
