package vector

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"testing"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/store"
)

func token(i int64) string { return fmt.Sprintf("%064x", i) }

func fixture(t *testing.T) (*store.DB, *Pair) {
	t.Helper()
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	gen, err := db.BeginGeneration(t.Context(), "{}")
	if err != nil {
		t.Fatal(err)
	}
	return db, New(db, gen.ID, 5, config.Vector{CacheMB: 1})
}

func insert(t *testing.T, p *Pair, file int64, vs ...[]float32) {
	t.Helper()
	name := token(file)
	if _, err := p.db.Write.Exec("INSERT INTO blobs(id,name,path,size,kind,language,status,last_seen,updated) VALUES(?,?,'a',0,'text','go','ready',0,0)", file, name); err != nil {
		t.Fatal(err)
	}
	for part, v := range vs {
		if _, err := p.db.Write.Exec("INSERT INTO chunk_vectors VALUES(?,?,?,1,?)", p.gen, file, part, Pack([]string{token(file + int64(part)*100000)}, [][]float32{v})); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.db.Write.Exec("INSERT INTO path_vectors VALUES(?,?,?)", p.gen, file, Pack([]string{name}, vs[:1])); err != nil {
		t.Fatal(err)
	}
}

func TestCosineScopeAndRestart(t *testing.T) {
	db, p := fixture(t)
	ctx := t.Context()
	q := []float32{0, 0, 0, 0, 1}
	insert(t, p, 1, []float32{1, 0, 0, 0, 0})
	insert(t, p, 2, []float32{0, 0, 0, 0, -1})
	insert(t, p, 20001, q)
	insert(t, p, 99999, q)
	check := func(scope []int64, want []Hit) {
		t.Helper()
		got, err := p.Chunks.Search(ctx, q, scope, 10)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v: %v", got, want, err)
		}
	}
	want := []Hit{{token(20001), 1}, {token(1), 0}, {token(2), -1}}
	check(nil, nil)
	// The endpoints match a contiguous range's width, but one ID is outside it.
	check([]int64{1, 20001, 3}, want[:2])
	check([]int64{1, 2, 20001}, want)
	dir := db.App.DataDir()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p = New(db, p.gen, 5, config.Vector{CacheMB: 1})
	scope := make([]int64, 100000)
	for j := range scope {
		scope[j] = int64(j + 1)
	}
	for _, n := range []int{1, 19999, 20000, 20001, 50000, 100000} {
		expected := want
		switch {
		case n == 1:
			expected = want[1:2]
		case n <= 20000:
			expected = want[1:]
		case n == 100000:
			expected = []Hit{want[0], {token(99999), 1}, want[1], want[2]}
		}
		check(scope[:n], expected)
	}
	if got, err := p.Chunks.Search(ctx, q, []int64{99999, 20001}, 1); err != nil || !slices.Equal(got, want[:1]) {
		t.Fatal(got, err)
	}
	if _, err = db.Write.Exec("DELETE FROM blobs WHERE id=20001"); err != nil {
		t.Fatal(err)
	}
	p.Invalidate(20001)
	check([]int64{20001}, nil)
}

func TestSharedCacheEvictionAndBypass(t *testing.T) {
	_, p := fixture(t)
	q := []float32{1, 0, 0, 0, 0}
	for file := range int64(3) {
		insert(t, p, file+1, q)
	}
	insert(t, p, 4, q, q, q)
	// Two single-block files fit. Never cache a partial multi-block file.
	single := Pack([]string{token(1)}, [][]float32{q})
	p.cache.stats.Capacity = 2 * (entryBytes + blockBytes + int64(cap(slices.Clone(single))))
	search := func(idx *Index, files ...int64) []Hit {
		t.Helper()
		got, err := idx.Search(t.Context(), q, files, 20)
		if err != nil {
			t.Fatal(err)
		}
		if s := p.Stats(); s.Used > s.Capacity {
			t.Fatal(s)
		}
		return got
	}
	search(p.Chunks, 1, 2)
	search(p.Chunks, 1)
	if got := search(p.Paths, 3); len(got) != 1 || got[0].ID != "path_"+token(3) {
		t.Fatal(got)
	}
	if p.Stats().Evictions != 1 || p.cache.items[key{1, false}] == nil || p.cache.items[key{2, false}] != nil {
		t.Fatal(p.Stats())
	}
	repeated := search(p.Chunks, 1, 2, 3, 4)
	if len(repeated) != 6 || p.cache.items[key{4, false}] != nil {
		t.Fatal(repeated)
	}
	p.Configure(config.Vector{})
	if got := search(p.Chunks, 1, 2, 3, 4); !slices.Equal(got, repeated) || p.Stats().Used != 0 {
		t.Fatal(got, p.Stats())
	}
	p.Configure(config.Vector{CacheMB: 1})
	if len(search(p.Chunks, 4)) != 3 || len(search(p.Chunks, 4)) != 3 {
		t.Fatal("incomplete cached file")
	}
	p.Invalidate(4)
	if p.Stats().Used != 0 {
		t.Fatal(p.Stats())
	}
}

func TestConcurrentLoadsCancelAndCorruption(t *testing.T) {
	db, p := fixture(t)
	q := []float32{1, 0, 0, 0, 0}
	insert(t, p, 1, q)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			hits, err := p.Chunks.Search(t.Context(), q, []int64{1}, 1)
			if err != nil || len(hits) != 1 {
				t.Error(hits, err)
			}
		})
	}
	wg.Wait()
	if s := p.Stats(); s.Misses != 1 || s.Hits != 11 {
		t.Fatal(s)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Chunks.Search(ctx, q, []int64{1}, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := p.Chunks.Search(t.Context(), q[:3], []int64{1}, 1); err == nil {
		t.Fatal("dimension mismatch")
	}
	if _, err := db.Write.Exec("UPDATE chunk_vectors SET data=x'00'"); err != nil {
		t.Fatal(err)
	}
	p.Invalidate(1)
	if _, err := p.Chunks.Search(t.Context(), q, []int64{1}, 1); err == nil || p.Stats().Used != 0 {
		t.Fatal(err)
	}
	for _, v := range [][]float32{{0}, {float32(math.NaN())}, {2}} {
		if VerifyBlock(Pack([]string{token(1)}, [][]float32{v}), 1, map[string]bool{token(1): true}) == nil {
			t.Fatal(v)
		}
	}
}
