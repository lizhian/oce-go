package monitoring

import (
	"context"
	"testing"
	"time"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/retrieval"
	"github.com/lizhian/oce-go/internal/store"
)

func TestReportWindowsAndFlush(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := store.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config.Config{Dir: root, Monitoring: config.Monitoring{
		Enabled: true, FlushMaxBuffer: 50, FlushIntervalSeconds: 3600,
		ResourceSampleIntervalSeconds: 3600, CleanupIntervalSeconds: 3600,
		RetrievalAuditEnabled: true,
	}}
	r := Start(db, cfg)
	r.API(Call{"POST", "/batch-upload", 200, 12.9})
	r.API(Call{"POST", "/batch-upload", 503, 20})
	r.Token(models.Usage{Kind: "embed", Model: "m1", Prompt: 5})
	r.Token(models.Usage{Kind: "intent", Model: "m2", CredentialID: 73, Prompt: 6, Completion: 2})
	r.Search(retrieval.Audit{Latency: 700, Hits: 4, Intent: "U", Query: "slow", Scope: 1001})
	r.Search(retrieval.Audit{Latency: 200, Hits: 0, Intent: "U", Scope: 20})
	r.Close()
	if r.Dropped.Load() != 0 {
		t.Fatal("telemetry dropped")
	}
	r.flush([]event{{time.Now().Add(-26 * time.Hour).UnixMilli(), "api", Call{"POST", "/batch-upload", 500, 60}}})
	s, err := r.Stats(ctx, 24)
	if err != nil {
		t.Fatal(err)
	}
	calls := s["api_calls"].(object)
	if s["tokens_total"] != 13 || calls["count"] != 2 || calls["error_count"] != 1 ||
		calls["p95_latency_ms"] != 20 || s["retrieval"].(object)["empty_rate"] != 0.5 {
		t.Fatal(s)
	}
	c, err := r.Calls(ctx, 48, "hour")
	if err != nil || len(c["errors"].([]object)) != 2 || len(c["buckets"].([]object)) < 2 {
		t.Fatal(c, err)
	}
	v, err := r.Tokens(ctx, 24, "day")
	if err != nil || v["tokens_total"] != 13 || v["credentials"].([]object)[0]["credential_id"] != int64(73) {
		t.Fatal(v, err)
	}
	for _, empty := range []bool{false, true} {
		d, err := r.Details(ctx, 24, 1, empty)
		if err != nil {
			t.Fatal(err)
		}
		list := d["items"].([]object)
		if len(list) != 1 || (empty && list[0]["query_text"] != nil) || (!empty && list[0]["query_text"] != "slow") {
			t.Fatal(list)
		}
	}
	rv, err := r.Retrieval(ctx, 24, "hour")
	if err != nil || len(rv["scopes"].([]object)) != 2 {
		t.Fatal(rv, err)
	}
}

func TestDisabledRecorder(t *testing.T) {
	r := Start(nil, config.Config{})
	r.API(Call{Method: "GET"})
	r.Search(retrieval.Audit{Query: "private"})
	r.Close()
	if r.ch != nil || r.Dropped.Load() != 0 {
		t.Fatal("disabled recorder retained events")
	}
}
