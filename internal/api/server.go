// Package api exposes the ACE/OCE protocol on PocketBase's router. OCE
// deliberately does not register PocketBase's built-in management endpoints.
package api

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/engine"
	"github.com/lizhian/oce-go/internal/models"
	"github.com/lizhian/oce-go/internal/monitoring"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

type object = map[string]any
type action func(*http.Request) (any, error)
type server struct {
	e   *engine.Engine
	mux *router.Router[*core.RequestEvent]
}

func New(e *engine.Engine) (http.Handler, error) {
	mux := router.NewRouter(func(w http.ResponseWriter, r *http.Request) (*core.RequestEvent, router.EventCleanupFunc) {
		ev := new(core.RequestEvent)
		ev.Request = r
		ev.Response = w
		ev.App = e.DB.App
		return ev, nil
	})
	s := server{e, mux}
	s.add("GET", "/health", 200, func(*http.Request) (any, error) { return object{"status": "ok"}, nil })
	s.add("GET", "/version", 200, func(*http.Request) (any, error) { return object{"name": "oce", "version": "0.3.1"}, nil })
	s.add("POST", "/find-missing", 200, s.missing)
	s.add("POST", "/batch-upload", 200, s.upload)
	s.add("POST", "/checkpoint-blobs", 200, s.checkpoint)
	s.add("POST", "/agents/blob-status", 200, s.status)
	s.add("POST", "/agents/codebase-retrieval", 200, s.retrieve)
	s.admin()
	s.reports()
	handler, err := mux.BuildMux()
	if err != nil {
		return nil, err
	}
	cfg := e.State().Settings
	ui := filepath.Join(cfg.Dir, "ui")
	if info, err := os.Stat(filepath.Join(ui, "index.html")); err == nil && info.Mode().IsRegular() {
		root, err := os.OpenRoot(ui)
		if err != nil {
			return nil, err
		}
		wrapper := http.NewServeMux()
		wrapper.Handle("/ui/", http.StripPrefix("/ui/", http.FileServerFS(root.FS())))
		wrapper.Handle("/", handler)
		handler = wrapper
	}
	return cors(cfg.Origins, handler), nil
}
func (s server) add(method, path string, okStatus int, fn action) {
	cfg := s.e.State().Settings
	admin := strings.HasPrefix(path, "/admin/")
	key := cfg.APIKey
	if admin {
		key = cfg.AdminKey
	}
	s.mux.Route(method, path, func(ev *core.RequestEvent) error {
		start := time.Now()
		r, w := ev.Request, ev.Response
		code := okStatus
		var result any
		var err error
		if path != "/health" && path != "/version" {
			err = authorize(r, key, admin)
			if err == nil && !admin {
				err = s.e.State().Blocked
			}
		}
		if err == nil {
			result, err = fn(r)
		}
		if err != nil {
			var detail any
			code, detail = errorDetail(err)
			result = object{"detail": detail}
			if code == 503 {
				w.Header().Set("Retry-After", "0")
			}
		}
		if code == http.StatusNoContent {
			w.WriteHeader(code)
		} else {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			if e := json.NewEncoder(w).Encode(result); e != nil {
				slog.Debug("write response", "err", e)
			}
		}
		if path != "/health" {
			s.e.Metrics.API(monitoring.Call{Endpoint: path, Method: method, Status: code, Latency: float64(time.Since(start)) / 1e6})
		}
		return nil
	})
}
func authorize(r *http.Request, key string, admin bool) error {
	h := r.Header.Get("Authorization")
	msg := ""
	switch {
	case h == "":
		msg = "You didn't provide an API key."
	case !strings.HasPrefix(h, "Bearer "):
		msg = "Invalid API key format. Expected 'Bearer <key>'"
	case subtle.ConstantTimeCompare([]byte(h[7:]), []byte(key)) != 1:
		msg = "Invalid API key provided"
		if admin {
			msg = "Invalid admin key provided"
		}
	default:
		return nil
	}
	return &responseError{401, object{"error": object{"message": msg, "type": "invalid_request_error", "param": nil, "code": "invalid_api_key"}}}
}

type responseError struct {
	code   int
	detail any
}

func (e *responseError) Error() string { return fmt.Sprint(e.detail) }
func errorDetail(err error) (int, any) {
	var re *responseError
	var patch *config.PatchError
	switch {
	case errors.As(err, &re):
		return re.code, re.detail
	case errors.As(err, &patch):
		detail := object{"message": patch.Message, "code": patch.Code}
		for k, v := range patch.Details {
			detail[k] = v
		}
		return 422, detail
	case errors.Is(err, store.ErrScope):
		return 400, "[SCOPE_REQUIRED] " + err.Error()
	case errors.Is(err, store.ErrToken):
		return 400, "[INVALID_CHECKPOINT_TOKEN] " + err.Error()
	case errors.Is(err, store.ErrMissingChain):
		return 404, "[NEEDS_RESET] " + err.Error()
	case errors.Is(err, store.ErrConflict):
		return 409, "[CREDENTIAL_CONFLICT] " + err.Error()
	case errors.Is(err, store.ErrCredential):
		return 422, err.Error()
	case errors.Is(err, sql.ErrNoRows):
		return 404, "credential not found"
	case errors.Is(err, models.ErrNotReady), errors.Is(err, engine.ErrReindex), errors.Is(err, engine.ErrCredential), errors.Is(err, store.ErrDeleting):
		return 503, "[SERVICE_NOT_READY] " + err.Error()
	case errors.Is(err, context.Canceled):
		return 499, "request cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return 504, "request timeout"
	default:
		slog.Error("request failed", "err", err)
		return 500, "Internal Server Error"
	}
}

func validation(reason, msg string, loc ...any) error {
	return &responseError{422, []object{{"type": reason, "loc": loc, "msg": msg, "input": nil}}}
}
func decode(r *http.Request, dst any) error {
	const maxRequest = 128 << 20
	if r.ContentLength > maxRequest {
		return &responseError{413, "Request too large"}
	}
	// PocketBase rewinds its request body on EOF. Decode the underlying
	// stream once so a strict second-value check never sees the first value again.
	var body io.Reader = r.Body
	if rewind, ok := r.Body.(*router.RereadableReadCloser); ok {
		body = rewind.ReadCloser
	}
	limited := &io.LimitedReader{R: body, N: maxRequest + 1}
	d := json.NewDecoder(limited)
	if err := d.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return validation("missing", "Field required", "body")
		}
		var bad *json.UnmarshalTypeError
		if errors.As(err, &bad) {
			return validation("value_error", "Invalid field value", "body", bad.Field)
		}
		return validation("json_invalid", "JSON decode error", "body", 0)
	}
	if extra := d.Decode(new(any)); limited.N == 0 {
		return &responseError{413, "Request too large"}
	} else if extra != io.EOF {
		return validation("json_invalid", "JSON decode error", "body", d.InputOffset())
	}
	return nil
}

func cors(allow string, next http.Handler) http.Handler {
	allowed := map[string]bool{}
	for origin := range strings.SplitSeq(allow, ",") {
		v := strings.TrimRight(strings.TrimSpace(origin), "/")
		if v != "" {
			allowed[v] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Add("Vary", "Origin")
			if allowed[origin] || allowed["*"] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
			}
			if r.Method == "OPTIONS" && r.Header.Get("Access-Control-Request-Method") != "" {
				if !allowed[origin] && !allowed["*"] {
					http.Error(w, "Disallowed CORS origin", 400)
					return
				}
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.Header().Set("Access-Control-Max-Age", "600")
				w.Write([]byte("OK"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
