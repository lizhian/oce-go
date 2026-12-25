package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAdminUI(t *testing.T) {
	dir := t.TempDir()
	backend := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	h, err := withAdminUI(backend, dir)
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Fatalf("%s got %d want %d", path, w.Code, want)
		}
		return w
	}
	if get("/", 302).Header().Get("Location") != "/ui/" {
		t.Fatal("wrong root redirect")
	}
	if get("/ui", http.StatusTemporaryRedirect).Header().Get("Location") != "/ui/" {
		t.Fatal("missing trailing slash redirect")
	}
	get("/admin/stats", 401)
	get("/ui/missing", 404)
	get("/ui/.env", 404)
	index := get("/ui/", 200)
	if !strings.Contains(index.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("missing frame protection")
	}
	links := regexp.MustCompile(`(?:href|src)="([^"]+)"`).FindAllStringSubmatch(index.Body.String(), -1)
	if len(links) < 2 {
		t.Fatal("no embedded scripts or styles")
	}
	for _, match := range links {
		asset := match[1]
		if !strings.HasPrefix(asset, "/") {
			asset = "/ui/" + asset
		}
		if !strings.HasPrefix(asset, "/ui/") || get(asset, 200).Body.Len() == 0 {
			t.Fatal(asset)
		}
	}
	override := filepath.Join(dir, "ui")
	if err = os.Mkdir(override, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(override, "index.html"), []byte("custom"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err = withAdminUI(backend, dir)
	if err != nil {
		t.Fatal(err)
	}
	if get("/ui/", 200).Body.String() != "custom" {
		t.Fatal("operator override not served")
	}
	get("/ui/panel.js", 404)
	if err := os.Symlink("..", filepath.Join(override, "outside")); err == nil {
		if err := os.WriteFile(filepath.Join(dir, "private"), []byte("secret"), 0600); err != nil {
			t.Fatal(err)
		}
		get("/ui/outside/private", 404)
	}
	if err := os.Rename(override, filepath.Join(dir, "previous-ui")); err != nil {
		t.Fatal("admin handler kept the override directory open:", err)
	}
}
