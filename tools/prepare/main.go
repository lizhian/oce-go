// Command prepare verifies the pinned official archives and packs only the
// libraries needed by the current target. No runtime network access is needed.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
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

type release struct{ zvec, zhash, parsers, phash string }

var releases = map[string]release{
	"darwin-arm64":  {"darwin-arm64.tar.gz", "10afd19a955e7596f6723ca3d61a55874d733c8b4195c40f5744bffbc6da17bd", "macos-arm64", "7097f715d07688e6c12740908c712e67d5672aeb05971dec3b65d19cf7080159"},
	"linux-amd64":   {"linux-x64.tar.gz", "659810bd858afcf4b7ba167a934d42757bddd2a947dfa3181c32c810e6c16c46", "linux-x86_64", "935c0990f08cde9f41ff5519de5129b6b73acebcc80a6db647a1aadf5ca19a77"},
	"linux-arm64":   {"linux-arm64.tar.gz", "d029bd47653177601a074fbfe6b5c815dceb5d28dc5f7a21494c2ce839d92bee", "linux-aarch64", "0ec614cb4dac12551cd7be4273b6c561a342face69b50e1b486db0baf7260ea2"},
	"windows-amd64": {"windows-x64.zip", "2094dd1a3f749fce146aba4ecf0f5c485f2b85baf770deb5221425c2a987e9b7", "windows-x86_64", "03e64093297c3bde2139704af580fc80e34eac1bb08b98f737a325a6f6ee6766"},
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
	wanted := map[string]bool{prefix + "zvec_c_api" + ext: true}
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
	z, err := download("zvec-ai/zvec-go/releases/download/v0.9.0", "zvec-libs-"+r.zvec, r.zhash)
	if err != nil {
		return err
	}
	if strings.HasSuffix(r.zvec, ".zip") {
		rd, e := zip.NewReader(bytes.NewReader(z), int64(len(z)))
		if e != nil {
			return e
		}
		for _, f := range rd.File {
			if wanted[filepath.Base(f.Name)] {
				src, e := f.Open()
				if e != nil {
					return e
				}
				e = write(f.Name, src)
				src.Close()
				if e != nil {
					return e
				}
			}
		}
	} else {
		rd, e := gzip.NewReader(bytes.NewReader(z))
		if e != nil {
			return e
		}
		defer rd.Close()
		if err = unpack(rd, write); err != nil {
			return err
		}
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
	return os.Rename(out.Name(), "internal/native/assets/"+target+".zip")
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
