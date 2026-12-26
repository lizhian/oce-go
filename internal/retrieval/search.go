package retrieval

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/vector"
	"golang.org/x/sync/errgroup"
)

type Audit struct {
	Query       string             `json:"query"`
	Scope       int                `json:"scope_size"`
	Intent      string             `json:"intent"`
	Source      string             `json:"intent_source"`
	Reason      string             `json:"intent_decision_reason"`
	PathBoosted bool               `json:"path_boosted"`
	Stages      map[string]float64 `json:"stages"`
	Hits        int                `json:"result_count"`
	Latency     float64            `json:"latency_ms"`
}
type Searcher struct {
	DB     *store.DB
	Gen    string
	Index  *vector.Pair
	Models *models.Client
}

type DebugOptions struct {
	DefaultTopK     *int
	FinalSelectK    *int
	VectorThreshold *float64
	ConfidenceFloor *float64
	SkipRerank      bool
	SkipPathBoost   bool
}

type DebugTrace struct {
	Symbols       []string `json:"symbols"`
	Variants      []string `json:"variants"`
	PathMatches   int      `json:"path_matches"`
	DenseCount    int      `json:"dense_count"`
	ExactCount    int      `json:"exact_count"`
	FusedCount    int      `json:"fused_count"`
	RerankedCount int      `json:"reranked_count"`
	AfterFloor    int      `json:"after_floor_count"`
	FinalCount    int      `json:"final_count"`
}

func (s Searcher) Search(ctx context.Context, query string, files []int64) ([]Hit, Audit, error) {
	hits, a, _, err := s.search(ctx, query, files, DebugOptions{})
	return hits, a, err
}

func (s Searcher) SearchDebug(ctx context.Context, query string, files []int64, opts DebugOptions) ([]Hit, Audit, DebugTrace, error) {
	return s.search(ctx, query, files, opts)
}

func (s Searcher) search(ctx context.Context, query string, files []int64, opts DebugOptions) ([]Hit, Audit, DebugTrace, error) {
	started := time.Now()
	c := s.Models.Cfg
	if opts.DefaultTopK != nil {
		c.Search.DefaultTopK = *opts.DefaultTopK
	}
	if opts.FinalSelectK != nil {
		c.Search.FinalSelectK = *opts.FinalSelectK
	}
	if opts.VectorThreshold != nil {
		c.Search.VectorThreshold = *opts.VectorThreshold
	}
	if opts.ConfidenceFloor != nil {
		c.Search.ConfidenceFloor = *opts.ConfidenceFloor
	}
	cfg := c.Search
	a := Audit{Scope: len(files), Stages: map[string]float64{}}
	trace := DebugTrace{Symbols: []string{}, Variants: []string{}}
	if c.Monitoring.StoreQueryText {
		a.Query = query
	}
	if len(files) == 0 {
		return nil, a, trace, nil
	}
	mark := started
	stage := func(name string) { a.Stages[name] += float64(time.Since(mark)) / 1e6; mark = time.Now() }
	extracted := symbols(query)
	if len(extracted) > 0 {
		trace.Symbols = slices.Clone(extracted)
	}
	d := classify(query)
	if cfg.IntentClassificationEnabled {
		a.Intent = d.intent
		a.Reason = d.reason
		a.Source = "rule_hard"
		if !d.hard {
			a.Source = "rule_only"
			if pred := s.Models.Intent(ctx, query); pred.Choice != "" && pred.Confidence >= cfg.IntentProviderMinConfidence {
				a.Intent = pred.Choice
				a.Source = "provider"
			}
		}
		stage("intent")
	}
	effective := a.Intent
	if effective == "" {
		effective = d.intent
	}
	a.PathBoosted = !opts.SkipPathBoost && cfg.PathIndexEnabled && (a.Intent == "P" || d.intent == "P")
	variants := []string{query}
	if cfg.QueryRewriteEnabled && a.Intent != "C" && a.Intent != "O" {
		variants = s.Models.Rewrite(ctx, query)
		stage("rewrite")
	}
	if !a.PathBoosted && (a.Intent == "M" || a.Intent == "") {
		if parts := clauses(query); len(parts) >= 2 {
			for _, p := range parts {
				if !slices.Contains(variants, p) {
					variants = append(variants, p)
				}
			}
		}
	}
	if len(variants) > 0 {
		trace.Variants = slices.Clone(variants)
	}
	pathScores := map[string]float64{}
	if a.PathBoosted {
		for _, v := range append([]string{query}, variants...) {
			q, err := s.Models.Query(ctx, v)
			if err != nil {
				break
			}
			paths, err := s.Index.Paths.Search(ctx, q, files, 20)
			if err != nil {
				slog.Warn("path recall unavailable", "err", err)
				break
			}
			for _, hit := range paths {
				name := strings.TrimPrefix(hit.ID, "path_")
				if prev, ok := pathScores[name]; !ok || hit.Score > prev {
					pathScores[name] = hit.Score
				}
			}
		}
	}
	trace.PathMatches = len(pathScores)
	dense, err := s.recall(ctx, c, files, variants)
	stage("dense")
	if err != nil && (!a.PathBoosted || len(pathScores) == 0) {
		return nil, a, trace, err
	}
	seenDense := map[string]bool{}
	for _, group := range dense {
		for _, h := range group {
			seenDense[h.ID] = true
		}
	}
	trace.DenseCount = len(seenDense)
	var exact []Hit
	if !a.PathBoosted && len(files) <= cfg.ExactMaxScopeBlobs {
		timeout, cancel := context.WithTimeout(ctx, time.Duration(cfg.ExactTimeoutSeconds*float64(time.Second)))
		exact, err = s.DB.Exact(timeout, s.Gen, files, extracted, cfg.DefaultTopK)
		cancel()
		if err != nil {
			slog.Warn("exact recall unavailable", "err", err)
			exact = nil
		}
		stage("exact")
	}
	trace.ExactCount = len(exact)
	hits := fuse(dense, cfg)
	if a.PathBoosted {
		hits, err = s.boost(ctx, hits, pathScores, cfg.PathBoostWeight, files)
		if err != nil {
			return nil, a, trace, err
		}
	} else {
		limit := cfg.DefaultTopK
		if c.LLM.RerankEnabled {
			limit = c.LLM.MaxCandidates
		}
		hits = mergeExact(hits, exact, effective, cfg.DefaultTopK, limit)
	}
	trace.FusedCount = len(hits)
	stage("fuse")
	if !opts.SkipRerank {
		hits = s.Models.Rerank(ctx, query, hits)
		stage("rerank")
	}
	trace.RerankedCount = len(hits)
	biased := func(h Hit) float64 {
		if a.PathBoosted {
			return h.Score
		}
		return h.Score * priority(h.Path)
	}
	slices.SortStableFunc(hits, func(x, y Hit) int { return cmp.Compare(biased(y), biased(x)) })
	if c.LLM.RerankEnabled && a.Intent != "U" {
		hits = s.Models.RankLLM(ctx, query, hits, 0)
		stage("llm_rerank")
	}
	if !a.PathBoosted && effective == "S" {
		promote(query, hits, extracted)
	}
	hits = slices.DeleteFunc(hits, func(h Hit) bool { return biased(h) < cfg.ConfidenceFloor })
	trace.AfterFloor = len(hits)
	hits = selectHits(hits, cfg, a.Intent)
	trace.FinalCount = len(hits)
	stage("select")
	a.Hits = len(hits)
	a.Latency = float64(time.Since(started)) / 1e6
	return hits, a, trace, ctx.Err()
}

func (s Searcher) recall(ctx context.Context, c config.Config, files []int64, variants []string) ([][]Hit, error) {
	var out [][]Hit
	for _, query := range variants {
		planned := plan(query, c.Search)
		k := c.Search.DefaultTopK
		if len(planned) > 1 {
			k = c.Search.PerQueryTopK
		}
		groups := make([][]Hit, len(planned))
		g, ctx := errgroup.WithContext(ctx)
		for i, q := range planned {
			g.Go(func() error {
				v, err := s.Models.Query(ctx, q)
				if err != nil {
					return err
				}
				result, err := s.Index.Chunks.Search(ctx, v, files, k)
				if err != nil {
					return err
				}
				ids := make([]string, 0, len(result))
				scores := map[string]float64{}
				for _, h := range result {
					if h.Score >= c.Search.VectorThreshold {
						ids = append(ids, h.ID)
						scores[h.ID] = h.Score
					}
				}
				if len(ids) == 0 {
					return nil
				}
				hits, err := s.DB.Hits(ctx, s.Gen, ids)
				if err != nil {
					return err
				}
				for j := range hits {
					if _, ok := slices.BinarySearch(files, hits[j].File); !ok {
						return errors.New("content vector outside workspace; run reindex")
					}
					hits[j].Score = scores[hits[j].ID]
				}
				groups[i] = hits
				return nil
			})
		}
		if err := g.Wait(); err != nil {
			return nil, err
		}
		out = append(out, groups...)
	}
	return out, nil
}
func (s Searcher) boost(ctx context.Context, hits []Hit, scores map[string]float64, weight float64, files []int64) ([]Hit, error) {
	covered := map[string]bool{}
	for j, h := range hits {
		hits[j].Score += weight * scores[h.Name]
		covered[h.Name] = true
	}
	var missing []string
	for name := range scores {
		if !covered[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		more, err := s.DB.FirstByPath(ctx, s.Gen, missing)
		if err != nil {
			return nil, err
		}
		for _, h := range more {
			if _, ok := slices.BinarySearch(files, h.File); !ok {
				return nil, errors.New("path vector outside workspace; run reindex")
			}
			h.Score = scores[h.Name]
			hits = append(hits, h)
		}
	}
	sortScores(hits)
	return hits, nil
}
