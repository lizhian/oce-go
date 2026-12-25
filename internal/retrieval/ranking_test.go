package retrieval

import (
	"cmp"
	"encoding/json"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/lizhian/oce-go/internal/config"
)

func TestUpstreamRanking(t *testing.T) {
	data, err := os.ReadFile("../../testdata/upstream/ranking.json")
	if err != nil {
		t.Fatal(err)
	}
	var tc struct {
		Pool, Fused, Priority []Hit
		Groups                [][]int
		Exact                 []int
		Plans                 map[string][]string
		Merged, Selected      map[string][]Hit
		Formatted             string
	}
	if err = json.Unmarshal(data, &tc); err != nil {
		t.Fatal(err)
	}
	c := config.Retrieval{QueryDecompositionEnabled: true, QueryMaxQueries: 4, QueryMinFacetChars: 8,
		RRFK: 60, QueryFacetWeight: 0.75, DefaultTopK: 6, MaxChunksPerPath: 2, FinalSelectK: 10,
		MaxContextChars: 130, OverlapThreshold: .6}
	for q, want := range tc.Plans {
		if got := plan(q, c); !slices.Equal(got, want) {
			t.Errorf("plan %q: %q vs %q", q, got, want)
		}
	}
	get := func(indices []int) []Hit {
		var out []Hit
		for _, i := range indices {
			out = append(out, tc.Pool[i])
		}
		return out
	}
	compare := func(name string, got, want []Hit) {
		t.Helper()
		if !slices.EqualFunc(got, want, func(a, b Hit) bool { return a.ID == b.ID && math.Abs(a.Score-b.Score) < 1e-10 }) {
			t.Errorf("%s: %v vs %v", name, got, want)
		}
	}
	var groups [][]Hit
	for _, g := range tc.Groups {
		groups = append(groups, get(g))
	}
	dense := fuse(groups, c)
	compare("fuse", dense, tc.Fused)
	for k, want := range tc.Merged {
		compare("merge "+k, mergeExact(slices.Clone(dense), get(tc.Exact), k, 6, 6), want)
	}
	prioritized := slices.Clone(tc.Pool)
	slices.SortStableFunc(prioritized, func(a, b Hit) int { return cmp.Compare(b.Score*priority(b.Path), a.Score*priority(a.Path)) })
	compare("priority", prioritized, tc.Priority)
	for k, want := range tc.Selected {
		compare("select "+k, selectHits(tc.Pool, c, k), want)
	}
	if got := Format(get([]int{0, 2, 5})); got != tc.Formatted {
		t.Errorf("format %q vs %q", got, tc.Formatted)
	}
}
