package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/lizhian/oce-go/internal/config"
)

func (s server) admin() {
	s.add("GET", "/admin/settings", 200, s.settings)
	s.add("PATCH", "/admin/settings", 200, s.settings)
	s.add("GET", "/admin/workspaces", 200, s.workspaces)
	s.add("PATCH", "/admin/workspaces/{chain}", 200, s.labelWorkspace)
	s.add("GET", "/admin/workspaces/{chain}/files", 200, s.workspaceFiles)
	s.add("GET", "/admin/retrieval/debug", 200, s.retrievalDebugInfo)
	s.add("POST", "/admin/retrieval/debug", 200, s.retrievalDebugRun)
	s.add("GET", "/admin/credentials", 200, s.credentials)
	s.add("POST", "/admin/credentials", 201, s.save)
	s.add("PATCH", "/admin/credentials/{credential_id}", 200, s.save)
	s.add("DELETE", "/admin/credentials/{credential_id}", 204, s.save)
	s.add("POST", "/admin/credentials/{credential_id}/duplicate", 201, s.save)
	s.add("POST", "/admin/credentials/reload", 200, s.reload)
	s.add("GET", "/admin/queue", 200, s.queue)
	s.add("POST", "/admin/queue/reset", 200, s.reset)
	s.add("POST", "/admin/queue/requeue-stale", 200, s.requeue)
	s.add("POST", "/admin/gc", 200, s.gc)
	s.add("GET", "/admin/bench/retrieval-config", 200, s.bench)
	s.add("POST", "/admin/bench/retrieval-config", 200, s.bench)
}
func (s server) settings(r *http.Request) (any, error) {
	state := s.e.State()
	if r.Method == "PATCH" {
		var patch config.Overrides
		if err := decode(r, &patch); err != nil {
			return nil, err
		}
		if len(patch) == 0 {
			return nil, &responseError{422, "请提供需要修改的设置"}
		}
		next, err := s.e.SaveSettings(r.Context(), patch)
		if err != nil {
			return nil, err
		}
		state = next
	}
	return object{"settings": state.PanelSettings()}, nil
}

func (s server) credentials(r *http.Request) (any, error) {
	list, err := s.e.DB.Credentials(r.Context())
	return object{"credentials": list}, err
}
func (s server) save(r *http.Request) (any, error) {
	var id int64
	if raw := r.PathValue("credential_id"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, validation("int_parsing", "Input should be a valid integer", "path", "credential_id")
		}
		if n <= 0 {
			return nil, &responseError{404, "credential not found"}
		}
		id = n
	}
	if r.Method == "DELETE" {
		return nil, s.e.DB.DeleteCredential(r.Context(), id)
	}
	var patch map[string]json.RawMessage
	if err := decode(r, &patch); err != nil {
		return nil, err
	}
	if id == 0 {
		for _, k := range []string{"kind", "name", "api_key"} {
			if _, ok := patch[k]; !ok {
				return nil, validation("missing", "Field required", "body", k)
			}
		}
	}
	return s.e.DB.SaveCredential(r.Context(), id, id != 0 && r.Method == "POST", patch)
}
func (s server) reload(r *http.Request) (any, error) {
	if err := s.e.Reload(r.Context()); err != nil {
		return object{"reloaded": false, "pool_size": 0, "reason": "[SERVICE_NOT_READY] " + err.Error()}, nil
	}
	return object{"reloaded": true, "pool_size": 1, "reason": nil}, nil
}
func (s server) queue(r *http.Request) (any, error) {
	ctx := r.Context()
	n, pending, err := s.e.Queue.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	var count int
	err = s.e.DB.Read.QueryRowContext(ctx, "SELECT count(*) FROM blobs WHERE status='pending'").Scan(&count)
	return object{"enabled": s.e.State().Settings.Worker.Enabled, "main_size": n, "inflight": len(pending), "db_pending": count}, err
}
func (s server) reset(r *http.Request) (any, error) {
	var in = struct {
		Mode    string `json:"mode"`
		Requeue bool   `json:"requeue"`
	}{"sync", true}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Mode != "purge" && in.Mode != "sync" {
		return nil, validation("literal_error", "Input should be 'sync' or 'purge'", "body", "mode")
	}
	if s.e.State().Settings.Worker.Enabled {
		return nil, &responseError{409, "worker is running; stop it before resetting the queue"}
	}
	ctx := r.Context()
	ids, err := s.e.DB.Pending(ctx)
	if err != nil {
		return nil, err
	}
	removed, added, err := s.e.Queue.Reset(ctx, ids, in.Mode == "purge", in.Requeue)
	if err != nil {
		return nil, err
	}
	n, _, err := s.e.Queue.Snapshot(ctx)
	return object{"removed": removed, "requeued": added, "queue_size": n, "db_pending": len(ids)}, err
}
func (s server) requeue(r *http.Request) (any, error) {
	in := struct {
		Hours int `json:"stale_hours"`
		Limit int `json:"limit"`
	}{24, 100}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Hours < 0 || in.Limit < 1 {
		return nil, &responseError{422, "invalid stale_hours or limit"}
	}
	if !s.e.State().Settings.Worker.Enabled {
		return object{"requeued_count": 0}, nil
	}
	ctx := r.Context()
	ids, err := s.e.DB.IDs(ctx, "SELECT id FROM blobs WHERE status='pending' AND updated<=? ORDER BY updated LIMIT ?", time.Now().Add(-time.Duration(in.Hours)*time.Hour).UnixMilli(), in.Limit)
	if err != nil {
		return nil, err
	}
	n, err := s.e.Queue.Add(ctx, ids)
	return object{"requeued_count": n}, err
}
func (s server) gc(r *http.Request) (any, error) {
	in := struct {
		Days  int  `json:"ttl_days"`
		Dry   bool `json:"dry_run"`
		Limit int  `json:"limit"`
	}{30, true, 1000}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	if in.Days < 0 || in.Limit < 1 {
		return nil, &responseError{422, "invalid ttl_days or limit"}
	}
	return s.e.GC(r.Context(), in.Dry, in.Days, in.Limit)
}
func (s server) bench(r *http.Request) (any, error) {
	st := s.e.State()
	if st.Settings.HotConfig != "allow" {
		return nil, &responseError{409, "hot retrieval config disabled; start with OCE_BENCH_HOT_CONFIG=allow"}
	}
	var reloaded any
	if r.Method == "POST" {
		var patch config.Hot
		if err := decode(r, &patch); err != nil {
			return nil, err
		}
		next, err := s.e.Patch(r.Context(), patch)
		if err != nil {
			return nil, err
		}
		_, flag := patch["flags"]["rerank_enabled"]
		reloaded = flag || len(patch["rerank"]) > 0
		st = next
	}
	return object{"generation": st.Generation, "effective": st.Settings.Effective(), "reranker_reloaded": reloaded}, nil
}
