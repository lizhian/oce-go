package api

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
)

// An operator-provided UI still takes priority over the compiled panel.
func withAdminUI(api http.Handler, dataDir string) (http.Handler, error) {
	files, err := fs.Sub(panel, panelDir)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(dataDir, "ui")
	if info, err := os.Stat(filepath.Join(dir, "index.html")); err == nil && info.Mode().IsRegular() {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return nil, err
		}
		files = root.FS()
	}
	assets := http.StripPrefix("/ui/", http.FileServerFS(files))
	mux := http.NewServeMux()
	mux.Handle("GET /{$}", http.RedirectHandler("/ui/", http.StatusFound))
	mux.HandleFunc("GET /ui/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		assets.ServeHTTP(w, r)
	})
	mux.Handle("/", api)
	return mux, nil
}
