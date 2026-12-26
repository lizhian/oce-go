package api

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/engine"
	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/testutil"
	"github.com/lizhian/oce-go/internal/vector"
)

func mockVector(text string) []float32 {
	low := strings.ToLower(text)
	switch {
	case strings.Contains(low, "calculate_total") || strings.Contains(low, "calc"):
		return []float32{1, 0, 0, 0}
	case strings.Contains(low, "verify_token") || strings.Contains(low, "auth"):
		return []float32{0, 1, 0, 0}
	case strings.Contains(low, "extra"):
		return []float32{0, 0, 1, 0}
	default:
		inv := float32(1 / math.Sqrt(2))
		return []float32{inv, inv, 0, 0}
	}
}

func TestRetrievalDebug(t *testing.T) {
	dir := testutil.NativeDir(t)
	if dir == "" {
		return
	}
	var rerankCalls atomic.Int32
	var embedStatus atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/embeddings":
			if code := embedStatus.Load(); code != 0 {
				w.WriteHeader(int(code))
				return
			}
			var req struct {
				Input []string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			data := make([]map[string]any, len(req.Input))
			for i, text := range req.Input {
				data[i] = map[string]any{"index": i, "embedding": mockVector(text)}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":  data,
				"usage": map[string]any{"total_tokens": len(req.Input) * 4},
			})
		case "/v1/rerank":
			rerankCalls.Add(1)
			var req struct {
				Documents []string `json:"documents"`
				TopN      int      `json:"top_n"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			results := make([]map[string]any, 0, len(req.Documents))
			for i, doc := range req.Documents {
				score := 0.42
				if strings.Contains(doc, "calculate_total") {
					score = 0.95
				}
				results = append(results, map[string]any{"index": i, "relevance_score": score})
			}
			if req.TopN > 0 && len(results) > req.TopN {
				results = results[:req.TopN]
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": results,
				"meta":    map[string]any{"tokens": map[string]any{"input_tokens": 12}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()

	env := strings.Join([]string{
		"API_KEY=client-key",
		"ADMIN_API_KEY=admin-key",
		"REDIS_URL=",
		"WORKER_ENABLED=false",
		"EMBED_ENDPOINT=" + mock.URL + "/v1/embeddings",
		"EMBED_API_KEY=mock-embed-key",
		"EMBED_MODEL=mock-embed",
		"EMBED_DIMENSIONS=4",
		"RERANK_ENABLED=true",
		"RERANK_ENDPOINT=" + mock.URL + "/v1/rerank",
		"RERANK_API_KEY=mock-rerank-key",
		"RERANK_MODEL=mock-rerank",
		"MONITORING_ENABLED=true",
		"MONITORING_RETRIEVAL_AUDIT_ENABLED=true",
		"MONITORING_FLUSH_INTERVAL_SECONDS=0.1",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(env), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Read(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	libs, err := native.Load(filepath.Join(dir, "runtime"))
	if err != nil {
		t.Fatal(err)
	}
	if err := vector.Init(libs.Zvec); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = vector.Shutdown() }()
	db, err := store.Open(filepath.Join(dir, "pb_data"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	e, err := engine.Open(ctx, cfg, db, libs)
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = e.Close()
		}
	}()
	handler, err := New(e)
	if err != nil {
		t.Fatal(err)
	}

	do := func(method, path, key string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}

	// Auth checks: missing key and client API_KEY must be rejected.
	for _, tc := range []struct {
		method, path, key string
		body              any
	}{
		{"GET", "/admin/retrieval/debug", "", nil},
		{"GET", "/admin/retrieval/debug", "client-key", nil},
		{"POST", "/admin/retrieval/debug", "", map[string]any{"query": "test"}},
		{"POST", "/admin/retrieval/debug", "client-key", map[string]any{"query": "test"}},
	} {
		if w := do(tc.method, tc.path, tc.key, tc.body); w.Code != 401 {
			t.Fatalf("%s %s (key=%q) got %d want 401: %s", tc.method, tc.path, tc.key, w.Code, w.Body.String())
		}
	}

	// Seed two workspace blobs and one extra blob outside the checkpoint.
	upload := do("POST", "/batch-upload", "client-key", map[string]any{
		"blobs": []map[string]string{
			{"path": "src/calc.go", "content": "package calc\n\nfunc calculate_total(items []int) int {\n\tsum := 0\n\tfor _, n := range items {\n\t\tsum += n\n\t}\n\treturn sum\n}\n"},
			{"path": "src/auth.go", "content": "package auth\n\nfunc verify_token(token string) bool {\n\treturn len(token) > 0\n}\n"},
		},
	})
	if upload.Code != 200 {
		t.Fatalf("upload failed: %d %s", upload.Code, upload.Body.String())
	}
	var upResp struct {
		Names []string `json:"blob_names"`
	}
	if err := json.Unmarshal(upload.Body.Bytes(), &upResp); err != nil {
		t.Fatal(err)
	}
	cp := do("POST", "/checkpoint-blobs", "client-key", map[string]any{
		"blobs":     map[string]any{"added_blobs": upResp.Names, "deleted_blobs": []string{}},
		"workspace": map[string]string{"project": "demo", "branch": "main", "worktree": "/tmp/demo"},
	})
	if cp.Code != 200 {
		t.Fatalf("checkpoint failed: %d %s", cp.Code, cp.Body.String())
	}
	var cpResp struct {
		Token string `json:"new_checkpoint_id"`
	}
	if err := json.Unmarshal(cp.Body.Bytes(), &cpResp); err != nil {
		t.Fatal(err)
	}
	chain, _, ok := strings.Cut(cpResp.Token, ":")
	if !ok {
		t.Fatalf("invalid checkpoint token: %q", cpResp.Token)
	}
	extra := do("POST", "/batch-upload", "client-key", map[string]any{
		"blobs": []map[string]string{
			{"path": "src/extra.go", "content": "package extra\n\nfunc extra_helper() string {\n\treturn \"ok\"\n}\n"},
		},
	})
	if extra.Code != 200 {
		t.Fatalf("extra upload failed: %d %s", extra.Code, extra.Body.String())
	}

	// GET metadata returns workspace and live config defaults.
	info := do("GET", "/admin/retrieval/debug", "admin-key", nil)
	if info.Code != 200 {
		t.Fatalf("GET info got %d: %s", info.Code, info.Body.String())
	}
	var infoResp struct {
		Workspaces []store.WorkspaceIndex `json:"workspaces"`
		Config     struct {
			DefaultTopK  int    `json:"default_top_k"`
			FinalSelectK int    `json:"final_select_k"`
			Rerank       bool   `json:"rerank_enabled"`
			EmbedModel   string `json:"embed_model"`
			RerankModel  string `json:"rerank_model"`
			Blocked      string `json:"blocked"`
		} `json:"config"`
	}
	if err := json.Unmarshal(info.Body.Bytes(), &infoResp); err != nil {
		t.Fatal(err)
	}
	if len(infoResp.Workspaces) != 1 || infoResp.Workspaces[0].Chain != chain || infoResp.Workspaces[0].Project != "demo" {
		t.Fatalf("unexpected workspaces: %+v", infoResp.Workspaces)
	}
	if infoResp.Config.DefaultTopK != 30 || infoResp.Config.FinalSelectK != 10 || !infoResp.Config.Rerank ||
		infoResp.Config.EmbedModel != "mock-embed" || infoResp.Config.RerankModel != "mock-rerank" || infoResp.Config.Blocked != "" {
		t.Fatalf("unexpected config: %+v", infoResp.Config)
	}

	// Validation errors -> 422.
	for _, body := range []map[string]any{
		{"query": ""},
		{"query": "   "},
		{"query": strings.Repeat("a", 16385)},
		{"query": "ok", "default_top_k": 0},
		{"query": "ok", "default_top_k": 201},
		{"query": "ok", "final_select_k": 0},
		{"query": "ok", "final_select_k": 51},
		{"query": "ok", "vector_threshold": 1.5},
		{"query": "ok", "confidence_floor": -0.1},
	} {
		if w := do("POST", "/admin/retrieval/debug", "admin-key", body); w.Code != 422 {
			t.Fatalf("body %v got %d want 422: %s", body, w.Code, w.Body.String())
		}
	}

	// Missing chain -> 404.
	if w := do("POST", "/admin/retrieval/debug", "admin-key", map[string]any{
		"query": "calculate_total",
		"chain": "00000000000000000000000000000000",
	}); w.Code != 404 {
		t.Fatalf("missing chain got %d want 404: %s", w.Code, w.Body.String())
	}

	// Scoped workspace run with rerank enabled.
	runScoped := do("POST", "/admin/retrieval/debug", "admin-key", map[string]any{
		"query": "Where is calculate_total defined?",
		"chain": chain,
	})
	if runScoped.Code != 200 {
		t.Fatalf("scoped debug failed: %d %s", runScoped.Code, runScoped.Body.String())
	}
	var res engine.DebugResult
	if err := json.Unmarshal(runScoped.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Scope != 2 || len(res.Hits) == 0 || res.Hits[0].Rank != 1 || res.Hits[0].Path != "src/calc.go" {
		t.Fatalf("unexpected scoped result: scope=%d hits=%+v", res.Scope, res.Hits)
	}
	if !strings.Contains(res.Text, "src/calc.go") {
		t.Fatalf("formatted_retrieval missing src/calc.go: %q", res.Text)
	}
	if res.Trace.FinalCount != len(res.Hits) || len(res.Trace.Symbols) == 0 || res.Trace.Symbols[0] != "calculate_total" {
		t.Fatalf("unexpected trace: %+v", res.Trace)
	}
	if rerankCalls.Load() == 0 {
		t.Fatal("expected rerank endpoint to be called")
	}
	if _, ok := res.Stages["rerank"]; !ok {
		t.Fatalf("expected rerank stage in %+v", res.Stages)
	}

	// A saved change affects the next search, without request-level overrides.
	beforeSave := rerankCalls.Load()
	if w := do("PATCH", "/admin/settings", "admin-key", object{"RERANK_ENABLED": false}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := do("POST", "/admin/retrieval/debug", "admin-key", object{"query": "Where is calculate_total defined?", "chain": chain}); w.Code != 200 || rerankCalls.Load() != beforeSave {
		t.Fatal("disabled reranker was still used", w.Code)
	}
	if w := do("PATCH", "/admin/settings", "admin-key", object{"RERANK_ENABLED": nil}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}

	// Unscoped run searches all ready blobs (including src/extra.go).
	runAll := do("POST", "/admin/retrieval/debug", "admin-key", map[string]any{
		"query": "calculate_total",
		"chain": "",
	})
	if runAll.Code != 200 {
		t.Fatalf("all-blobs debug failed: %d %s", runAll.Code, runAll.Body.String())
	}
	if rerankCalls.Load() == beforeSave {
		t.Fatal("reset did not restore the reranker")
	}
	var resAll engine.DebugResult
	if err := json.Unmarshal(runAll.Body.Bytes(), &resAll); err != nil {
		t.Fatal(err)
	}
	if resAll.Scope != 3 {
		t.Fatalf("expected scope_size=3 across all ready blobs, got %d", resAll.Scope)
	}

	// Overrides: final_select_k=1 and skip_rerank=true.
	beforeRerank := rerankCalls.Load()
	runSkip := do("POST", "/admin/retrieval/debug", "admin-key", map[string]any{
		"query":          "calculate_total",
		"chain":          chain,
		"final_select_k": 1,
		"skip_rerank":    true,
	})
	if runSkip.Code != 200 {
		t.Fatalf("skip rerank debug failed: %d %s", runSkip.Code, runSkip.Body.String())
	}
	var resSkip engine.DebugResult
	if err := json.Unmarshal(runSkip.Body.Bytes(), &resSkip); err != nil {
		t.Fatal(err)
	}
	if len(resSkip.Hits) != 1 || resSkip.Trace.FinalCount != 1 {
		t.Fatalf("expected 1 hit, got len=%d trace=%+v", len(resSkip.Hits), resSkip.Trace)
	}
	if rerankCalls.Load() != beforeRerank {
		t.Fatalf("rerank was called despite skip_rerank=true: %d -> %d", beforeRerank, rerankCalls.Load())
	}
	if _, ok := resSkip.Stages["rerank"]; ok {
		t.Fatalf("unexpected rerank stage when skip_rerank=true: %+v", resSkip.Stages)
	}

	// skip_path_boost disables path boost even on explicit path lookup.
	runNoBoost := do("POST", "/admin/retrieval/debug", "admin-key", map[string]any{
		"query":           "src/calc.go",
		"chain":           chain,
		"skip_path_boost": true,
	})
	if runNoBoost.Code != 200 {
		t.Fatalf("skip path boost failed: %d %s", runNoBoost.Code, runNoBoost.Body.String())
	}
	var resNoBoost engine.DebugResult
	if err := json.Unmarshal(runNoBoost.Body.Bytes(), &resNoBoost); err != nil {
		t.Fatal(err)
	}
	if resNoBoost.Boost {
		t.Fatalf("expected path_boosted=false when skip_path_boost=true")
	}

	// Upstream embedding error -> 502 with sanitized error detail.
	embedStatus.Store(403)
	runErr := do("POST", "/admin/retrieval/debug", "admin-key", map[string]any{
		"query": "calculate_total",
		"chain": chain,
	})
	embedStatus.Store(0)
	if runErr.Code != http.StatusBadGateway {
		t.Fatalf("upstream 403 got %d want 502: %s", runErr.Code, runErr.Body.String())
	}
	var errResp struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(runErr.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errResp.Detail, "model returned HTTP 403") {
		t.Fatalf("unexpected upstream error detail: %q", errResp.Detail)
	}

	// Flush metrics by closing the engine, then assert zero search rows recorded.
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	closed = true
	var searchRows int
	if err := db.Read.QueryRowContext(ctx, "SELECT count(*) FROM metrics WHERE kind='search'").Scan(&searchRows); err != nil {
		t.Fatal(err)
	}
	if searchRows != 0 {
		t.Fatalf("debug retrieval polluted search metrics: %d rows", searchRows)
	}
}
