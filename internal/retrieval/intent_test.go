package retrieval

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestPythonIntentParity(t *testing.T) {
	data, err := os.ReadFile("../../testdata/upstream/intent.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Query, Intent  string
		Symbols, Parts []string
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		d, syms, parts := classify(tc.Query), symbols(tc.Query), clauses(tc.Query)
		if d.intent != tc.Intent || !slices.Equal(syms, tc.Symbols) || !slices.Equal(parts, tc.Parts) {
			t.Errorf("%q: got %s %q %q, want %s %q %q", tc.Query, d.intent, syms, parts, tc.Intent, tc.Symbols, tc.Parts)
		}
	}
	t.Log("cases", len(cases))
}
