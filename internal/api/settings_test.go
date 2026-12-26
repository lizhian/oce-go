package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/engine"
	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/testutil"
)

func TestAdminSettings(t *testing.T) {
	dir := testutil.NativeDir(t)
	if dir == "" {
		return
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(config.Init(dir))
	cfg, err := config.Read(dir, "")
	check(err)
	cfg.Worker.Enabled, cfg.Monitoring.Enabled = false, false
	cfg.AdminKey, cfg.APIKey, cfg.RedisURL, cfg.HotConfig = "private-admin", "private-client", "", ""
	cfg.Search.DefaultTopK = 42
	cfg.Rerank.TopN = 7
	cfg.Rerank.APIKey = ""
	cfg.Embed.APIKey = "private-embed"
	cfg.LLM.Proxy = "http://user:private-pass@127.0.0.1"
	cfg.Rerank.Endpoint = "https://example.com/rerank?token=private-token"
	libs, err := native.Load(filepath.Join(dir, "runtime"))
	check(err)
	var db *store.DB
	var e *engine.Engine
	var handler http.Handler
	closeService := func() {
		if e != nil {
			check(e.Close())
			e = nil
		}
		if db != nil {
			check(db.Close())
			db = nil
		}
	}
	defer closeService()
	start := func() {
		closeService()
		db, err = store.Open(filepath.Join(dir, "pb_data"))
		check(err)
		e, err = engine.Open(t.Context(), cfg, db, libs)
		check(err)
		handler, err = New(e)
		check(err)
	}
	start()
	request := func(method, path, key, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s %s: got %d, want %d: %.300s", method, path, body, w.Code, status, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "private-") {
			t.Fatal("sensitive value in response")
		}
		return w.Body.String()
	}
	const path = "/admin/settings"
	for _, method := range []string{"GET", "PATCH"} {
		request(method, path, cfg.APIKey, "{}", 401)
	}
	settings := func(body string) map[string]object {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "PATCH"
		}
		var out struct{ Settings []object }
		check(json.Unmarshal([]byte(request(method, path, cfg.AdminKey, body, 200)), &out))
		result := map[string]object{}
		for _, f := range out.Settings {
			result[f["key"].(string)] = f
		}
		if len(result) != 88 || len(out.Settings) != len(result) {
			t.Fatal("missing or duplicate settings", len(result))
		}
		return result
	}
	const top = "RETRIEVAL_DEFAULT_TOP_K"
	all := settings("")
	if all["VECTOR_CACHE_TTL_MINUTES"]["value"] != float64(cfg.Vector.CacheTTLMinutes) {
		t.Fatal("wrong cache TTL")
	}
	settings(`{"VECTOR_CACHE_TTL_MINUTES":0}`)
	if e.Index.Stats().TTLMinutes != 0 || e.Index.Stats().Capacity != int64(cfg.Vector.CacheMB)<<20 {
		t.Fatal("TTL did not turn off independently")
	}
	settings(`{"VECTOR_CACHE_SIZE_MB":0}`)
	if e.Index.Stats().Capacity != 0 {
		t.Fatal("cache did not shut down")
	}
	settings(`{"VECTOR_CACHE_SIZE_MB":64,"VECTOR_CACHE_TTL_MINUTES":12}`)
	if e.Index.Stats().Capacity != 64<<20 {
		t.Fatal("cache resize failed")
	}
	request("PATCH", path, cfg.AdminKey, `{"VECTOR_CACHE_SIZE_MB":-1}`, 422)
	request("PATCH", path, cfg.AdminKey, `{"VECTOR_CACHE_TTL_MINUTES":-1}`, 422)
	request("PATCH", path, cfg.AdminKey, `{"VECTOR_CACHE_TTL_MINUTES":153722868}`, 422)
	if e.Index.Stats().TTLMinutes != 12 {
		t.Fatal("invalid TTL change")
	}
	start()
	if e.Index.Stats().Capacity != 64<<20 {
		t.Fatal("cache size not persisted")
	}
	if e.Index.Stats().TTLMinutes != 12 {
		t.Fatal("cache TTL not persisted")
	}
	settings(`{"VECTOR_CACHE_SIZE_MB":null,"VECTOR_CACHE_TTL_MINUTES":null}`)
	if e.Index.Stats().TTLMinutes != cfg.Vector.CacheTTLMinutes {
		t.Fatal("cache TTL default not restored")
	}
	if e.Index.Stats().Capacity != int64(cfg.Vector.CacheMB)<<20 {
		t.Fatal("cache default not restored")
	}
	if all[top]["value"] != 42.0 || all[top]["editable"] != true || all[top]["max"] != 200.0 ||
		all["RERANK_API_KEY"]["value"] != "••••••••" || all["PORT"]["editable"] != false || all["EMBED_MODEL"]["mode"] != "reindex" || all["ADMIN_API_KEY"]["mode"] != "secret" {
		t.Fatal("wrong settings metadata")
	}
	for _, body := range []string{
		`{}`, `null`, `{"PORT":9001}`, `{"API_KEY":null}`, `{"unknown":false}`,
		`{"RERANK_ENABLED":"false"}`, `{"RETRIEVAL_PATH_INDEX_ENABLED":false}`,
		`{"RETRIEVAL_DEFAULT_TOP_K":5,"RETRIEVAL_VECTOR_THRESHOLD":2}`,
		`{"RETRIEVAL_DEFAULT_TOP_K":1.5}`, `{"EMBED_TIMEOUT_SECONDS":0}`,
		`{"RERANK_MODEL":" "}`, `{"RETRIEVAL_INTENT_PROVIDER_BASE_URL":"https://example.org"}`,
	} {
		request("PATCH", path, cfg.AdminKey, body, 422)
	}
	if settings("")[top]["value"] != 42.0 {
		t.Fatal("partial update")
	}
	request("POST", "/admin/bench/retrieval-config", cfg.AdminKey, "{}", 409)
	saved := settings(`{"RETRIEVAL_DEFAULT_TOP_K":9,"RERANK_ENABLED":false}`)
	if saved[top]["overridden"] != true || saved[top]["value"] != 9.0 {
		t.Fatal(saved[top])
	}
	debug := func(want float64) {
		t.Helper()
		var out struct{ Config object }
		check(json.Unmarshal([]byte(request("GET", "/admin/retrieval/debug", cfg.AdminKey, "", 200)), &out))
		if out.Config["default_top_k"] != want || out.Config["rerank_enabled"] != false {
			t.Fatal(out.Config)
		}
	}
	debug(9)
	_, err = db.Write.Exec("CREATE TRIGGER fail_save BEFORE INSERT ON setting_overrides BEGIN SELECT RAISE(ABORT, 'write failed'); END")
	check(err)
	request("PATCH", path, cfg.AdminKey, `{"RETRIEVAL_DEFAULT_TOP_K":null,"RETRIEVAL_FINAL_SELECT_K":3}`, 500)
	debug(9)
	_, err = db.Write.Exec("DROP TRIGGER fail_save")
	check(err)
	cfg.Search.DefaultTopK = 33
	cfg.HotConfig = "allow"
	start()
	debug(9)
	request("POST", "/admin/bench/retrieval-config", cfg.AdminKey, `{"retrieval":{"default_top_k":13}}`, 200)
	settings(`{"RETRIEVAL_VECTOR_THRESHOLD":0.2}`)
	debug(13)
	start()
	debug(9)
	settings(`{"RETRIEVAL_DEFAULT_TOP_K":null}`)
	debug(33)
	start()
	debug(33)
	if settings("")[top]["overridden"] != false {
		t.Fatal("reset did not persist")
	}
	request("POST", "/admin/credentials", cfg.AdminKey, `{"kind":"rerank","model":"other","endpoint":"http://localhost:1234","name":"test","api_key":"private-credential","top_n":10}`, 201)
	if f := settings(`{"RERANK_TOP_N":10}`)["RERANK_TOP_N"]; f["editable"] != true || f["value"] != 10.0 {
		t.Fatal("pending credential activated on save", f)
	}
	check(e.Reload(t.Context()))
	f := settings("")["RERANK_TOP_N"]
	if f["editable"] != false || f["mode"] != "credential" || f["value"] != 10.0 {
		t.Fatal(f)
	}
	request("PATCH", path, cfg.AdminKey, `{"RERANK_TOP_N":9}`, 422)
	start()
	if field := settings("")["RERANK_TOP_N"]; field["mode"] != "credential" || field["value"] != 10.0 {
		t.Fatal("lost credential priority")
	}
}
