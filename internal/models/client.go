// Package models implements the upstream REST model protocols. Clients are
// immutable snapshots: in-flight requests retain their credentials on reload.
package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/store"
)

var ErrNotReady = errors.New("No active embedding credential or EMBED_API_KEY is configured")

type UpstreamError struct {
	Msg string
}

func (e *UpstreamError) Error() string { return e.Msg }

type Usage struct {
	CredentialID int64  `json:"credential_id"`
	Kind         string `json:"kind"`
	Model        string `json:"model"`
	Prompt       int    `json:"prompt_tokens"`
	Completion   int    `json:"completion_tokens"`
}
type meterKey struct{}

func Meter(ctx context.Context) (context.Context, *atomic.Int64) {
	counter := new(atomic.Int64)
	return context.WithValue(ctx, meterKey{}, counter), counter
}

type Client struct {
	Cfg                                   config.Config
	active                                map[string]store.Credential
	embed, rerank, rank, rewriter, intent *endpoint
	typeSafe                              bool
	sem                                   chan struct{}
	usage                                 func(Usage)
	cacheMu                               sync.Mutex
	cache                                 map[string]Prediction
	order                                 []string
}
type endpoint struct {
	id              int64
	url, key, model string
	client          *http.Client
	budget          limiter
}

func value[T any](p *T, fallback T) T {
	if p != nil {
		return *p
	}
	return fallback
}
func seconds(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

func New(c config.Config, creds []store.Credential, sink func(Usage)) (*Client, error) {
	active := map[string]store.Credential{}
	for _, row := range creds {
		if row.Status != "active" || active[row.Kind].ID != 0 {
			continue
		}
		if (row.Kind == "embed" || row.Kind == "rerank") && (row.Endpoint == nil || row.Model == nil) {
			continue
		}
		active[row.Kind] = row
	}
	return newClient(c, active, sink)
}

// WithSettings keeps the credentials of the running snapshot. Editing settings
// must not implicitly activate pending changes from the credentials page.
func (m *Client) WithSettings(c config.Config) (*Client, error) {
	return newClient(c, m.active, m.usage)
}

func newClient(c config.Config, active map[string]store.Credential, sink func(Usage)) (*Client, error) {
	e, r := active["embed"], active["rerank"]
	if e.Dimensions != nil && *e.Dimensions != c.Embed.Dimensions {
		return nil, errors.New("embedding credential dimensions do not match EMBED_DIMENSIONS")
	}
	c.Embed.MaxBatchSize = value(e.MaxBatchSize, c.Embed.MaxBatchSize)
	c.Embed.MaxBatchChars = value(e.MaxBatchChars, c.Embed.MaxBatchChars)
	c.Embed.MaxInputChars = value(e.MaxInputChars, c.Embed.MaxInputChars)
	c.Embed.InputOverlapChars = value(e.InputOverlapChars, c.Embed.InputOverlapChars)
	if c.Embed.InputOverlapChars >= c.Embed.MaxInputChars {
		return nil, errors.New("embedding input_overlap_chars must be smaller than max_input_chars")
	}
	c.Rerank.TopN = value(r.TopN, c.Rerank.TopN)
	c.Rerank.MinScore = value(r.MinScore, c.Rerank.MinScore)
	llm := active["llm_rerank"]
	c.LLM.MaxCandidates = value(llm.MaxCandidates, c.LLM.MaxCandidates)
	c.LLM.SnippetChars = value(llm.SnippetChars, c.LLM.SnippetChars)
	c.LLM.OutputTopK = value(llm.OutputTopK, c.LLM.OutputTopK)
	c.Search.QueryRewriteNum = value(active["query_rewrite"].NumRewrites, c.Search.QueryRewriteNum)
	makeEndpoint := func(kind, base, key, model, proxy string, timeout float64, tpm int) (*endpoint, error) {
		cr := active[kind]
		if cr.ID != 0 {
			base = value(cr.Endpoint, base)
			key = cr.APIKey
			model = value(cr.Model, model)
			timeout = float64(cr.Timeout)
			tpm = value(cr.TPMLimit, tpm)
		}
		if base != "" && !config.ValidURL(base) {
			return nil, fmt.Errorf("invalid %s endpoint", kind)
		}
		httpClient := &http.Client{Timeout: seconds(timeout), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if proxy != "" {
			u, err := url.Parse(proxy)
			if err != nil || u.Host == "" {
				return nil, fmt.Errorf("invalid %s proxy", kind)
			}
			tr := http.DefaultTransport.(*http.Transport).Clone()
			tr.Proxy = http.ProxyURL(u)
			httpClient.Transport = tr
		}
		return &endpoint{id: cr.ID, url: strings.TrimRight(base, "/"), key: key, model: model, client: httpClient, budget: limiter{limit: int(float64(tpm) * 0.9)}}, nil
	}
	m := &Client{active: active, usage: sink, cache: make(map[string]Prediction), sem: make(chan struct{}, c.Embed.MaxConcurrency)}
	var err error
	m.embed, err = makeEndpoint("embed", c.Embed.Endpoint, c.Embed.APIKey, c.Embed.Model, c.Embed.Proxy, c.Embed.TimeoutSeconds, 0)
	if err != nil {
		return nil, err
	}
	key := c.Rerank.APIKey
	if key == "" {
		key = c.Embed.APIKey
	}
	m.rerank, err = makeEndpoint("rerank", c.Rerank.Endpoint, key, c.Rerank.Model, "", c.Rerank.TimeoutSeconds, 0)
	if err != nil {
		return nil, err
	}
	m.rank, err = makeEndpoint("llm_rerank", c.LLM.BaseURL, c.LLM.APIKey, c.LLM.Model, c.LLM.Proxy, 120, c.LLM.TPMLimit)
	if err != nil {
		return nil, err
	}
	m.rewriter, err = makeEndpoint("query_rewrite", c.LLM.BaseURL, c.LLM.APIKey, c.Search.QueryRewriteModel, c.LLM.Proxy, 120, c.LLM.TPMLimit)
	if err != nil {
		return nil, err
	}
	intent := active["intent"]
	m.typeSafe = strings.Contains(value(intent.Endpoint, ""), "typesafe.ai") || (intent.Endpoint == nil && strings.EqualFold(value(intent.Provider, ""), "typesafe")) || (intent.ID == 0 && c.Search.IntentProviderAPIKey != "")
	base, key, model := c.LLM.BaseURL, c.LLM.APIKey, c.LLM.Model
	if m.typeSafe {
		base, key, model = c.Search.IntentProviderBaseURL, c.Search.IntentProviderAPIKey, c.Search.IntentProviderModel
	}
	m.intent, err = makeEndpoint("intent", base, key, model, c.LLM.Proxy, c.Search.IntentProviderTimeoutSeconds, c.LLM.TPMLimit)
	if err != nil {
		return nil, err
	}
	c.Embed.Model = m.embed.model
	c.Embed.Endpoint = m.embed.url
	m.Cfg = c
	return m, nil
}

func (m *Client) Ready() error {
	if m.embed.key == "" || m.embed.url == "" || m.embed.model == "" {
		return ErrNotReady
	}
	return nil
}

func (m *Client) record(ctx context.Context, e *endpoint, kind string, prompt, completion int) {
	if prompt < 0 || completion < 0 {
		return
	}
	if counter, ok := ctx.Value(meterKey{}).(*atomic.Int64); ok {
		counter.Add(int64(prompt) + 4*int64(completion))
	}
	if m.usage != nil {
		m.usage(Usage{e.id, kind, e.model, prompt, completion})
	}
}

type tokenEvent struct {
	at   time.Time
	cost int
}
type limiter struct {
	mu          sync.Mutex
	limit, used int
	events      []tokenEvent
}

func (l *limiter) wait(ctx context.Context, cost int) error {
	if l.limit == 0 {
		return nil
	}
	cost = min(cost, l.limit)
	for {
		l.mu.Lock()
		now := time.Now()
		for len(l.events) > 0 && now.Sub(l.events[0].at) >= time.Minute {
			l.used -= l.events[0].cost
			l.events = l.events[1:]
		}
		if l.used+cost <= l.limit {
			l.events = append(l.events, tokenEvent{now, cost})
			l.used += cost
			l.mu.Unlock()
			return nil
		}
		delay := time.Minute - now.Sub(l.events[0].at)
		l.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
}

func (e *endpoint) post(ctx context.Context, path string, payload, out any) error {
	if e.key == "" || e.url == "" {
		return &UpstreamError{"no model credential configured"}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	target := e.url
	if path != "" && !strings.HasSuffix(target, path) {
		target += path
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(data))
		if err != nil {
			return &UpstreamError{"invalid model URL"}
		}
		req.Header.Set("Authorization", "Bearer "+e.key)
		req.Header.Set("Content-Type", "application/json")
		res, err := e.client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return &UpstreamError{"model endpoint unavailable"}
		}
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			err = json.NewDecoder(io.LimitReader(res.Body, 128<<20)).Decode(out)
			res.Body.Close()
			if err != nil {
				return &UpstreamError{"invalid model response"}
			}
			return nil
		}
		res.Body.Close()
		if attempt >= 2 || (res.StatusCode != 429 && (path != "/embeddings" || res.StatusCode < 500)) {
			return &UpstreamError{fmt.Sprintf("model returned HTTP %d", res.StatusCode)}
		}
		delay := time.Duration(1<<attempt) * 500 * time.Millisecond
		if path == "/chat/completions" {
			delay = 20 * time.Second
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
