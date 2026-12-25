// Package native installs verified, platform-specific native libraries bundled
// at build time. Libraries remain loaded for the lifetime of the process.
package native

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
	sitter "github.com/tree-sitter/go-tree-sitter"
)

//go:embed assets/*.zip
var assets embed.FS

type Libraries struct {
	Zvec      string
	Languages map[string]*sitter.Language
}

func Load(dir string) (*Libraries, error) {
	target := runtime.GOOS + "-" + runtime.GOARCH
	file, err := assets.ReadFile("assets/" + target + ".zip")
	if err != nil {
		return nil, fmt.Errorf("native libraries for %s missing, run go run ./tools/prepare before building", target)
	}
	rd, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return nil, err
	}
	dir, err = filepath.Abs(filepath.Join(dir, fmt.Sprintf("%s-%x", target, sha256.Sum256(file))))
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	result := &Libraries{Languages: map[string]*sitter.Language{}}
	for _, f := range rd.File {
		path := filepath.Join(dir, f.Name)
		if err = install(path, f); err != nil {
			return nil, fmt.Errorf("extract %s: %w", f.Name, err)
		}
		symbol := strings.TrimPrefix(strings.TrimSuffix(f.Name, filepath.Ext(f.Name)), "lib")
		if symbol == "zvec_c_api" {
			result.Zvec = path
			continue
		}
		addr, e := lookup(path, symbol)
		if e != nil {
			return nil, fmt.Errorf("%s: %w", symbol, e)
		}
		var fn func() unsafe.Pointer
		purego.RegisterFunc(&fn, addr)
		lang := sitter.NewLanguage(fn())
		if lang.Inner == nil {
			return nil, fmt.Errorf("no grammar for %s", symbol)
		}
		parser := sitter.NewParser()
		e = parser.SetLanguage(lang)
		parser.Close()
		if e != nil {
			return nil, fmt.Errorf("%s: %w", symbol, e)
		}
		result.Languages[strings.TrimPrefix(symbol, "tree_sitter_")] = lang
	}
	return result, nil
}

func install(path string, f *zip.File) error {
	if s, err := os.Lstat(path); err == nil && s.Mode().IsRegular() && uint64(s.Size()) == f.UncompressedSize64 {
		old, err := os.Open(path)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, old)
		old.Close()
		if err == nil && fmt.Sprintf("%x", h.Sum(nil)) == f.Comment {
			return nil
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".extract-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	h := sha256.New()
	if _, err = io.Copy(io.MultiWriter(tmp, h), src); err != nil {
		return err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != f.Comment {
		return fmt.Errorf("checksum mismatch")
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
