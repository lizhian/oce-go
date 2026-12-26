package native_test

import (
	"path/filepath"
	"testing"

	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/testutil"
	sitter "github.com/tree-sitter/go-tree-sitter"
)

func TestOfflineLoad(t *testing.T) {
	tempDir := testutil.NativeDir(t)
	if tempDir == "" {
		return
	}
	root := filepath.Join(tempDir, "代码 仓库")
	lib, err := native.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(lib.Languages) != 32 {
		t.Fatalf("grammars: %d", len(lib.Languages))
	}
	for name, lang := range lib.Languages {
		p := sitter.NewParser()
		if err = p.SetLanguage(lang); err != nil {
			t.Fatal(name, err)
		}
		tree := p.Parse([]byte("package main\nfunc main() {}\n"), nil)
		if tree == nil || (name == "go" && tree.RootNode().HasError()) {
			t.Fatal(name)
		}
		tree.Close()
		p.Close()
	}
}
