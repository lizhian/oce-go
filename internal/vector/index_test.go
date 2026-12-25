package vector

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/lizhian/oce-go/internal/native"
	"github.com/lizhian/oce-go/internal/testutil"
)

func TestCosineScopeAndRestart(t *testing.T) {
	tempDir := testutil.NativeDir(t)
	if tempDir == "" {
		return
	}
	dir := tempDir
	libs, err := native.Load(filepath.Join(dir, "runtime"))
	if err != nil {
		t.Fatal(err)
	}
	if err = Init(libs.Zvec); err != nil {
		t.Fatal(err)
	}
	defer Shutdown()
	cfg := Config{4, 16, 128}
	pair, err := Open(dir, "g1", cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	q := []float32{1, 0, 0, 0}
	entries := []Entry{{"outside", 99999, q}, {"same", 20001, q}, {"perp", 1, []float32{0, 1, 0, 0}}, {"opposite", 2, []float32{-1, 0, 0, 0}}}
	for range 2 {
		if err = pair.Chunks.Upsert(entries); err != nil {
			t.Fatal(err)
		}
	}
	check := func(files []int64, exact bool, want []Hit) {
		t.Helper()
		got, e := pair.Chunks.Search(context.Background(), q, files, 10, 64, exact)
		if e != nil {
			t.Fatal(e)
		}
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for n, h := range got {
			if h.ID != want[n].ID || math.Abs(h.Score-want[n].Score) > 1e-5 {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	want := []Hit{{"same", 1}, {"perp", 0}, {"opposite", -1}}
	check(nil, false, nil)
	check([]int64{1, 2, 20001}, false, want)
	if err = pair.Close(); err != nil {
		t.Fatal(err)
	}
	pair, err = Open(dir, "g1", cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	defer pair.Close()
	if err = pair.Chunks.Verify([]string{"same", "opposite"}, map[string]int64{"same": 20001, "opposite": 2}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"missing", "perp"} {
		if err = pair.Chunks.Verify([]string{id}, map[string]int64{id: 9}); err == nil {
			t.Fatal("accepted missing or misattributed vector", id)
		}
	}
	scope := make([]int64, 100000)
	for j := range scope {
		scope[j] = int64(j + 1)
	}
	for _, n := range []int{1, 19999, 20000, 20001, 50000, 100000} {
		expected := want
		if n == 1 {
			expected = want[1:2]
		} else if n <= 20000 {
			expected = want[1:]
		} else if n == 100000 {
			expected = append([]Hit{{"outside", 1}}, want...)
		}
		check(scope[:n], true, expected)
	}
	if err = pair.Delete(20001); err != nil {
		t.Fatal(err)
	}
	check([]int64{20001}, true, nil)
}
