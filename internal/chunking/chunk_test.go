package chunking_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/lizhian/oce-go/internal/chunking"
	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/store"
	"github.com/lizhian/oce-go/internal/testutil"
)

func TestUpstreamChunks(t *testing.T) {
	dir := testutil.NativeDir(t)
	if dir == "" {
		return
	}
	lib, err := native.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := chunking.Chunker{Settings: config.Chunking{RecursiveSize: 6000, RecursiveOverlap: 200, ASTMaxSize: 1500}, Languages: lib.Languages}
	data, err := os.ReadFile("../../testdata/upstream/chunks.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []struct {
		Path, Content, Document string
		Expected                [][]any
	}
	if err = json.Unmarshal(data, &samples); err != nil {
		t.Fatal(err)
	}
	for _, sample := range samples {
		t.Run(sample.Path, func(t *testing.T) {
			if got := chunking.PathDocument(sample.Path); got != sample.Document {
				t.Errorf("path document %q vs %q", got, sample.Document)
			}
			got := c.Split(sample.Path, sample.Content)
			if len(got) != len(sample.Expected) {
				t.Fatalf("got %d chunks, want %d", len(got), len(sample.Expected))
			}
			for i, exp := range sample.Expected {
				part := got[i]
				if part.Start != int(exp[0].(float64)) || part.End != int(exp[1].(float64)) || store.Hash(part.Content) != exp[2] {
					t.Errorf("chunk %d: lines %d-%d, expected %v", i, part.Start, part.End, exp)
				}
			}
		})
	}
}
