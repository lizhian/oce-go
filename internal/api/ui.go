package api

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
)

// OpenInRoot confines each request to the override directory and releases
// the directory handle immediately, including on Windows.
type uiDirectory string

func (dir uiDirectory) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, fs.ErrNotExist
	}
	file, err := os.OpenInRoot(string(dir), name)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, fs.ErrPermission
		}
		return nil, fs.ErrNotExist
	}
	return file, nil
}

// An operator-provided UI still takes priority over the compiled panel.
func withAdminUI(api http.Handler, dataDir string) (http.Handler, error) {
	files, err := fs.Sub(panel, panelDir)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(dataDir, "ui")
	if info, err := os.Stat(filepath.Join(dir, "index.html")); err == nil && info.Mode().IsRegular() {
		files = uiDirectory(dir)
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
