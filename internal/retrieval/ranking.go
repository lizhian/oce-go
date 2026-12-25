package retrieval

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lizhian/oce-go/internal/config"
	"github.com/lizhian/oce-go/internal/store"
)

type Hit = store.Hit

var (
	boundary = regexp.MustCompile(`\r?\n+|[!?;。！？；]+|\.(?:\s|$)`)
	bullet   = regexp.MustCompile(`^\s*(?:[-*+]\s+|\d+[.)]\s*)`)
)

func plan(query string, c config.Retrieval) []string {
	q := strings.Join(strings.Fields(query), " ")
	if q == "" {
		return nil
	}
	out := []string{q}
	if !c.QueryDecompositionEnabled || c.QueryMaxQueries == 1 {
		return out
	}
	seen := map[string]bool{strings.ToLower(q): true}
	for _, part := range boundary.Split(query, -1) {
		s := strings.Join(strings.Fields(bullet.ReplaceAllString(part, "")), " ")
		k := strings.ToLower(s)
		if utf8.RuneCountInString(s) >= c.QueryMinFacetChars && !seen[k] {
			out = append(out, s)
			seen[k] = true
		}
	}
	if len(out) < 3 {
		return out[:1]
	}
	return out[:min(len(out), c.QueryMaxQueries)]
}
func priority(file string) float64 {
	p := strings.ToLower(strings.ReplaceAll(file, "\\", "/"))
	name := path.Base(p)
	stem, _, _ := strings.Cut(name, ".")
	switch stem {
	case "license", "notice", "copying":
		return .1
	case "readme":
		return 1
	}
	if strings.HasPrefix(stem, "readme") {
		return .2
	}
	if strings.Contains("/"+p, "/docs/") || slices.Contains([]string{".md", ".rst", ".txt"}, path.Ext(p)) {
		return .5
	}
	if strings.Contains("/"+p, "/tests/") || strings.HasPrefix(name, "test_") || name == "conftest.py" || strings.Contains(name, ".test.") || strings.Contains(name, ".spec.") {
		return .6
	}
	if slices.Contains([]string{"index.ts", "index.tsx", "index.js", "index.jsx", "types.ts"}, name) {
		return .85
	}
	return 1
}
func sortScores(hits []Hit) {
	slices.SortStableFunc(hits, func(a, b Hit) int { return cmp.Compare(b.Score, a.Score) })
}

func fuse(groups [][]Hit, c config.Retrieval) []Hit {
	if len(groups) == 1 {
		return groups[0]
	}
	positions := map[string]int{}
	var out []Hit
	maxScore := 0.0
	for i, list := range groups {
		weight := c.QueryFacetWeight
		if i == 0 {
			weight = 1
		}
		maxScore += weight / float64(c.RRFK+1)
		for j, h := range list {
			pos, ok := positions[h.ID]
			if !ok {
				pos = len(out)
				positions[h.ID] = pos
				h.Score = 0
				out = append(out, h)
			}
			out[pos].Score += weight / float64(c.RRFK+j+1)
		}
	}
	sortScores(out)
	out = out[:min(len(out), c.DefaultTopK)]
	for j := range out {
		out[j].Score /= maxScore
	}
	return out
}

func mergeExact(dense, exact []Hit, kind string, limit, candidates int) []Hit {
	if kind == "C" && len(dense) > 0 {
		seen := map[string]bool{}
		for _, h := range dense {
			seen[h.ID] = true
		}
		exact = slices.DeleteFunc(exact, func(h Hit) bool { return seen[h.ID] })
		n := min(limit, candidates)
		reserved := min(len(exact), max(1, n/3))
		anchor := dense[min(len(dense), max(n-reserved, 1))-1].Score
		for _, h := range exact[:reserved] {
			h.Score = min(h.Score, anchor)
			dense = append(dense, h)
		}
		sortScores(dense)
		return dense[:min(limit, len(dense))]
	}
	var out []Hit
	pos := map[string]int{}
	for _, list := range [][]Hit{exact, dense} {
		for _, h := range list {
			i, exists := pos[h.ID]
			if !exists {
				pos[h.ID] = len(out)
				out = append(out, h)
			} else if h.Score > out[i].Score {
				out[i] = h
			}
		}
	}
	sortScores(out)
	return out[:min(len(out), limit)]
}

var location = regexp.MustCompile(`(?i)实现位置|实现文件|源码位置|哪个文件|在哪个文件|在哪里定义|哪里定义|函数在哪|defined|definition|implementation`)

func promote(query string, hits []Hit, ids []string) {
	if !location.MatchString(query) || len(ids) == 0 {
		return
	}
	terms := make([]string, len(ids))
	for i, id := range ids {
		parts := strings.Split(id, "::")
		terms[i] = regexp.QuoteMeta(parts[len(parts)-1])
	}
	pattern := regexp.MustCompile(`(?ms)(?:#\[(?:tauri::command|pytauri::command)[^]]*\]|@(?:app|router)\.(?:get|post|put|patch|delete)\([^\n]*\))\s*(?:(?:pub|export)(?:\([^)]*\))?\s+)?(?:(?:async|default)\s+)?(?:fn|def|function)\s+(?:` + strings.Join(terms, "|") + `)\b`)
	marked := map[string]int{}
	for _, h := range hits {
		if pattern.MatchString(h.Content) {
			marked[h.ID] = 1
		}
	}
	slices.SortStableFunc(hits, func(a, b Hit) int { return marked[b.ID] - marked[a.ID] })
}

func selectHits(hits []Hit, c config.Retrieval, kind string) []Hit {
	per := c.MaxChunksPerPath
	switch kind {
	case "U":
		per = 1
	case "P", "S", "R":
		per = 2
	case "M", "O", "C", "F":
		per = 3
	}
	counts := map[string]int{}
	used := 0
	seen := map[string]bool{}
	var out []Hit
	for _, fresh := range []bool{true, false} {
		for _, h := range hits {
			if len(out) >= c.FinalSelectK {
				return out
			}
			if fresh != (counts[h.Path] == 0) || counts[h.Path] >= per || seen[h.ID] {
				continue
			}
			size := utf8.RuneCountInString(h.Content)
			if len(out) > 0 && used+size > c.MaxContextChars {
				continue
			}
			if slices.ContainsFunc(out, func(prev Hit) bool {
				if h.Path != prev.Path {
					return false
				}
				overlap := max(0, min(h.End, prev.End)-max(h.Start, prev.Start)+1)
				shorter := min(h.End-h.Start+1, prev.End-prev.Start+1)
				return float64(overlap)/float64(shorter) >= c.OverlapThreshold
			}) {
				continue
			}
			out = append(out, h)
			counts[h.Path]++
			used += size
			seen[h.ID] = true
		}
	}
	return out
}

// Match str.splitlines() in the upstream formatter without normalizing the
// contents used to compute blob and chunk identities.
var newlines = regexp.MustCompile(`\r\n|[\r\n\v\f\x1c-\x1e\x{85}\x{2028}\x{2029}]`)

func Format(hits []Hit) string {
	var b strings.Builder
	b.WriteString("The following code sections were retrieved:")
	for j, h := range hits {
		if j > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "\nPath: %s\nLines: %d-%d", h.Path, h.Start, h.End)
		lines := newlines.Split(h.Content, -1)
		if lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) == 0 {
			b.WriteByte('\n')
		}
		for i, line := range lines {
			fmt.Fprintf(&b, "\n%6d\t%s", h.Start+i, line)
		}
	}
	return b.String()
}
