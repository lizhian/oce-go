package models

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/store"
)

func TestProtocols(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing credential")
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		switch r.URL.Path {
		case "/v1/embeddings":
			in := payload["input"].([]any)
			if payload["dimensions"] != float64(2) || payload["encoding_format"] != "float" {
				t.Error(payload)
			}
			var data []any
			for j := len(in) - 1; j >= 0; j-- {
				v := []float32{1, 0}
				if in[j] == "bbbb" {
					v = []float32{0, 1}
				}
				data = append(data, map[string]any{"index": j, "embedding": v})
			}
			json.NewEncoder(w).Encode(map[string]any{"data": data, "usage": map[string]int{"total_tokens": len(data)}})
		case "/v1/rerank":
			w.Write([]byte(`{"results":[{"index":1,"relevance_score":0.82},{"index":99,"score":1},{"index":0,"score":0.01}],"meta":{"tokens":{"input_tokens":5}}}`))
		case "/v1/chat/completions":
			text := "2\n2.\n99"
			switch payload["temperature"].(float64) {
			case 0:
				text = `{"choice":"U","confidence":0.81}`
			case 0.2:
				text = "1. locate cache\n2. 搜索关键词\n3. use cache"
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": text}}}, "usage": map[string]int{"prompt_tokens": 1, "completion_tokens": 2}})
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Read(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Embed.Endpoint = srv.URL + "/v1"
	cfg.Embed.APIKey = "test"
	cfg.Embed.Dimensions = 2
	cfg.Embed.MaxInputChars = 4
	cfg.Embed.InputOverlapChars = 0
	cfg.LLM.BaseURL = srv.URL + "/v1"
	cfg.LLM.APIKey = "test"
	cfg.Search.IntentProviderAPIKey = ""
	cfg.Rerank.Endpoint = srv.URL + "/v1/rerank"
	cfg.Rerank.APIKey = "test"
	cfg.Rerank.Enabled = true
	m, err := New(cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, total := Meter(context.Background())
	v, err := m.Embed(ctx, []string{"aaaa", "bbbb", "aaaabbbb"})
	if err != nil {
		t.Fatal(err)
	}
	if v[0][0] != 1 || v[1][1] != 1 || math.Abs(float64(v[2][0])-math.Sqrt(.5)) > .0001 {
		t.Fatal(v)
	}
	hits := []store.Hit{{ID: "a", Content: "first"}, {ID: "b", Content: "second"}}
	if got := m.Rerank(ctx, "query", hits); len(got) != 1 || got[0].ID != "b" {
		t.Fatal(got)
	}
	if got := m.RankLLM(ctx, "query", hits, 2); len(got) != 1 || got[0].ID != "b" {
		t.Fatal(got)
	}
	if got := m.Intent(ctx, "query"); got.Choice != "U" {
		t.Fatal(got)
	}
	if got := m.Rewrite(ctx, "query"); len(got) != 3 || got[1] != "locate cache" {
		t.Fatal(got)
	}
	if total.Load() != 4+5+3*9 {
		t.Fatal(total.Load())
	}
}

func TestNormalize(t *testing.T) {
	v := []float32{3, 4}
	if err := normalize(v, v); err != nil || v[0] != .6 || v[1] != .8 {
		t.Fatal(v, err)
	}
	for _, x := range []float64{0, math.Inf(1), math.NaN()} {
		if normalize(v, []float64{x, 0}) == nil {
			t.Fatal("accepted invalid embedding", x)
		}
	}
}
