package models

import (
	"context"
	"fmt"
	"math"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"
)

func (m *Client) Query(ctx context.Context, text string) ([]float32, error) {
	vs, err := m.Embed(ctx, []string{m.Cfg.Embed.QueryInstruction + text})
	if err != nil {
		return nil, err
	}
	return vs[0], nil
}

func (m *Client) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	if err := m.Ready(); err != nil {
		return nil, err
	}
	cfg := m.Cfg.Embed
	var segments []string
	boundaries := []int{0}
	for _, s := range texts {
		if utf8.RuneCountInString(s) <= cfg.MaxInputChars {
			segments = append(segments, s)
		} else {
			chars := []rune(s)
			for start := 0; start < len(chars); {
				end := min(len(chars), start+cfg.MaxInputChars)
				if end < len(chars) {
					for j := end - 1; j >= start+cfg.MaxInputChars/2; j-- {
						if chars[j] == ' ' || chars[j] == '\n' {
							end = j + 1
							break
						}
					}
				}
				segments = append(segments, string(chars[start:end]))
				if end == len(chars) {
					break
				}
				start = max(start+1, end-cfg.InputOverlapChars)
			}
		}
		boundaries = append(boundaries, len(segments))
	}
	results := make([][]float32, len(segments))
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(cfg.MaxConcurrency)
	for start := 0; start < len(segments); {
		lo, n := start, 0
		for start < len(segments) && start-lo < cfg.MaxBatchSize {
			size := max(1, utf8.RuneCountInString(segments[start]))
			if start > lo && n+size > cfg.MaxBatchChars {
				break
			}
			n += size
			start++
		}
		hi := start
		group.Go(func() error {
			select {
			case m.sem <- struct{}{}:
			case <-gctx.Done():
				return gctx.Err()
			}
			defer func() { <-m.sem }()
			return m.embedBatch(gctx, segments[lo:hi], results[lo:hi])
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	out := make([][]float32, len(texts))
	for n := range texts {
		lo, hi := boundaries[n], boundaries[n+1]
		if hi == lo+1 {
			out[n] = results[lo]
			if err := normalize(out[n], results[lo]); err != nil {
				return nil, err
			}
			continue
		}
		pooled := make([]float64, cfg.Dimensions)
		for j := lo; j < hi; j++ {
			weight := float64(max(1, utf8.RuneCountInString(segments[j])))
			for k, value := range results[j] {
				pooled[k] += weight * float64(value)
			}
		}
		out[n] = make([]float32, cfg.Dimensions)
		if err := normalize(out[n], pooled); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Normalize after pooling so segment magnitudes retain their original weights.
func normalize[T float32 | float64](dst []float32, v []T) error {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return &UpstreamError{"invalid embedding norm"}
	}
	norm := math.Sqrt(sum)
	for j, x := range v {
		dst[j] = float32(float64(x) / norm)
	}
	return nil
}

func (m *Client) embedBatch(ctx context.Context, texts []string, out [][]float32) error {
	cfg := m.Cfg.Embed
	var res struct {
		Data []struct {
			Index     int
			Embedding []float32
		}
		Usage struct {
			Total int `json:"total_tokens"`
		}
	}
	err := m.embed.post(ctx, "/embeddings", map[string]any{"model": m.embed.model, "input": texts, "dimensions": cfg.Dimensions, "encoding_format": "float"}, &res)
	if err != nil {
		return err
	}
	if len(res.Data) != len(texts) {
		return &UpstreamError{fmt.Sprintf("embedding response count %d, expected %d", len(res.Data), len(texts))}
	}
	for _, r := range res.Data {
		if r.Index < 0 || r.Index >= len(out) || out[r.Index] != nil || len(r.Embedding) != cfg.Dimensions {
			return &UpstreamError{fmt.Sprintf("invalid embedding index or dimension, expected %d dimensions", cfg.Dimensions)}
		}
		out[r.Index] = r.Embedding
	}
	m.record(ctx, m.embed, "embed", res.Usage.Total, 0)
	return nil
}
