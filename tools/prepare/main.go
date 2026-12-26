// Command prepare verifies the pinned official archives and packs only the
// libraries needed by the current target. No runtime network access is needed.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

const grammars = "bash c c_sharp clojure cmake cpp dart dockerfile elixir erlang go haskell html java javascript julia kotlin lua make nim ocaml perl php python r ruby rust scala sql swift tsx zig"

type release struct{ parsers, phash string }

var releases = map[string]release{
	"darwin-arm64":  {"macos-arm64", "7097f715d07688e6c12740908c712e67d5672aeb05971dec3b65d19cf7080159"},
	"linux-amd64":   {"linux-x86_64", "935c0990f08cde9f41ff5519de5129b6b73acebcc80a6db647a1aadf5ca19a77"},
	"linux-arm64":   {"linux-aarch64", "0ec614cb4dac12551cd7be4273b6c561a342face69b50e1b486db0baf7260ea2"},
	"windows-amd64": {"windows-x86_64", "03e64093297c3bde2139704af580fc80e34eac1bb08b98f737a325a6f6ee6766"},
}

func main() {
	target := runtime.GOOS + "-" + runtime.GOARCH
	if len(os.Args) == 2 {
		target = os.Args[1]
	}
	if err := prepare(target); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func download(repo, name, want string) ([]byte, error) {
	var data []byte
	var err error
	if dir := os.Getenv("OCE_BUILD_CACHE"); dir != "" {
		data, err = os.ReadFile(filepath.Join(dir, name))
	} else {
		client := http.Client{Timeout: 5 * time.Minute}
		response, e := client.Get("https://github.com/" + repo + "/" + name)
		if e != nil {
			return nil, e
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			return nil, fmt.Errorf("%s: %s", name, response.Status)
		}
		data, err = io.ReadAll(io.LimitReader(response.Body, 64<<20))
	}
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != want {
		return nil, fmt.Errorf("checksum mismatch for %s", name)
	}
	return data, nil
}
func prepare(target string) error {
	r, ok := releases[target]
	if !ok {
		return fmt.Errorf("unsupported platform %s", target)
	}
	prefix, ext := "lib", ".so"
	if strings.HasPrefix(target, "darwin") {
		ext = ".dylib"
	}
	if strings.HasPrefix(target, "windows") {
		prefix = ""
		ext = ".dll"
	}
	wanted := map[string]bool{}
	for _, g := range strings.Fields(grammars) {
		wanted[prefix+"tree_sitter_"+g+ext] = true
	}
	out, err := os.CreateTemp("internal/native/assets", "bundle-*")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	w := zip.NewWriter(out)
	write := func(name string, src io.Reader) error {
		name = filepath.Base(name)
		if !wanted[name] {
			return nil
		}
		data, err := io.ReadAll(src)
		if err != nil {
			return err
		}
		f, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Comment: fmt.Sprintf("%x", sha256.Sum256(data))})
		if err != nil {
			return err
		}
		delete(wanted, name)
		_, err = f.Write(data)
		return err
	}
	p, err := download("xberg-io/tree-sitter-language-pack/releases/download/v1.14.3", "parsers-"+r.parsers+".tar.zst", r.phash)
	if err != nil {
		return err
	}
	rd, err := zstd.NewReader(bytes.NewReader(p))
	if err != nil {
		return err
	}
	defer rd.Close()
	if err = unpack(rd, write); err != nil {
		return err
	}
	if len(wanted) > 0 {
		return fmt.Errorf("missing libraries: %v", wanted)
	}
	if err = w.Close(); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	return os.Rename(out.Name(), "internal/native/assets/"+target+"-grammars.zip")
}
func unpack(rd io.Reader, write func(string, io.Reader) error) error {
	t := tar.NewReader(rd)
	for {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeReg {
			if err = write(h.Name, t); err != nil {
				return err
			}
		}
	}
}
