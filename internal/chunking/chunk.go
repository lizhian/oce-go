// Package chunking maps structural boundaries back onto complete source
// lines. Reported line numbers are one-based and inclusive.
package chunking

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/lizhian/oce-go/internal/config"
	sitter "github.com/tree-sitter/go-tree-sitter"
)

type Chunk struct {
	Start, End int
	Content    string
}
type Chunker struct {
	Settings  config.Chunking
	Languages map[string]*sitter.Language
}
type span struct{ lo, hi int } // zero-based, half open

var pythonNewline = regexp.MustCompile("\\r\\n|[\\r\\v\\f\\x1c-\\x1e\\x{85}\\x{2028}\\x{2029}]")

// Lines matches Python's str.splitlines() when computing source spans and
// displaying them. Blob identity always uses the original bytes.
func Lines(src string) []string {
	if src == "" {
		return nil
	}
	normalized := pythonNewline.ReplaceAllString(src, "\n")
	return strings.Split(strings.TrimSuffix(normalized, "\n"), "\n")
}

func meaningful(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) >= 0
}
func length(s string) int                { return utf8.RuneCountInString(s) }
func text(lines []string, r span) string { return strings.Join(lines[r.lo:r.hi], "\n") }
func trim(lines []string, r span) span {
	for r.hi > r.lo+1 && strings.TrimSpace(lines[r.hi-1]) == "" {
		r.hi--
	}
	return r
}
func (c Chunker) Split(name, src string) []Chunk {
	if strings.TrimSpace(src) == "" {
		return nil
	}
	lines := Lines(src)
	lang := Language(name)
	var spans []span
	limit := 6000
	switch lang {
	case "markdown":
		spans = markdown(lines)
	case "vue", "svelte":
		spans = component(lines, lang)
	case "jsp":
		spans = c.jsp(lines)
	default:
		if key := grammars[lang]; key != "" {
			spans = c.ast(src, lines, lang, c.Languages[key])
		}
	}
	fallback := len(spans) == 0
	if fallback {
		if !meaningful(src) {
			return nil
		}
		limit = max(limit, c.Settings.RecursiveSize)
		spans = recursive(lines, c.Settings.RecursiveSize, c.Settings.RecursiveOverlap, lang)
	}
	var chunks []Chunk
	for _, r := range spans {
		r = trim(lines, r)
		emit := func(lo, hi int) {
			if lo >= hi {
				return
			}
			s := text(lines, span{lo, hi})
			if (fallback && !meaningful(s)) || strings.TrimSpace(s) == "" {
				return
			}
			chunks = append(chunks, Chunk{lo + 1, hi, s})
		}
		// A single line over the cap is skipped. Truncating it would silently
		// break the mapping from line numbers to source text.
		start, n := r.lo, 0
		for j := r.lo; j < r.hi; j++ {
			size := length(lines[j])
			if j > start && n+1+size > limit {
				emit(start, j)
				start = j
				n = 0
			}
			if size > limit {
				start = j + 1
				n = 0
				continue
			}
			if j > start {
				n++
			}
			n += size
		}
		emit(start, r.hi)
	}
	return chunks
}
func tile(starts []int, n int) []span {
	starts = append(starts, 0, n)
	slices.Sort(starts)
	starts = slices.Compact(starts)
	var out []span
	for j := 1; j < len(starts); j++ {
		out = append(out, span{starts[j-1], starts[j]})
	}
	return out
}

// Preserve the recursive splitter's paragraph-first strategy and overlap
// when deciding cuts. Output spans themselves tile the original lines.
func recursive(lines []string, size, overlap int, lang string) []span {
	s := strings.Join(lines, "\n")
	sep := []string{"\n\n", "\n", " ", ""}
	if lang == "html" {
		sep = []string{"<body", "<div", "<p", "<br", "<li", "<h1", "<h2", "<h3", "<h4", "<h5", "<h6", "<span", "<table", "<tr", "<td", "<th", "<ul", "<ol", "<header", "<footer", "<nav", "<head", "<style", "<script", "<meta", "<title", ""}
	}
	starts := []int{0}
	offsets := make([]int, len(lines))
	for i := 1; i < len(lines); i++ {
		offsets[i] = offsets[i-1] + len(lines[i-1]) + 1
	}
	var split func(int, int, []string)
	split = func(lo, hi int, seps []string) {
		add := func(a, b int) {
			str := s[a:b]
			off := a + len(str) - len(strings.TrimLeftFunc(str, unicode.IsSpace))
			if off >= b {
				return
			}
			line, match := slices.BinarySearch(offsets, off)
			if !match {
				line--
			}
			starts = append(starts, line)
		}
		if length(s[lo:hi]) <= size {
			add(lo, hi)
			return
		}
		for len(seps) > 1 && !strings.Contains(s[lo:hi], seps[0]) {
			seps = seps[1:]
		}
		delim := seps[0]
		var cuts []int
		if delim == "" {
			for i := range s[lo:hi] {
				cuts = append(cuts, lo+i)
			}
		} else {
			cuts = []int{lo}
			for pos := lo; pos < hi; {
				n := strings.Index(s[pos:hi], delim)
				if n < 0 {
					break
				}
				if pos+n > lo {
					cuts = append(cuts, pos+n)
				}
				pos += n + len(delim)
			}
		}
		cuts = append(cuts, hi)
		first, total := 0, 0
		for j := 0; j < len(cuts)-1; j++ {
			count := length(s[cuts[j]:cuts[j+1]])
			if count >= size && len(seps) > 1 {
				if j > first {
					add(cuts[first], cuts[j])
				}
				split(cuts[j], cuts[j+1], seps[1:])
				first = j + 1
				total = 0
				continue
			}
			if total+count > size && j > first {
				add(cuts[first], cuts[j])
				for first < j && (total > overlap || total+count > size) {
					total -= length(s[cuts[first]:cuts[first+1]])
					first++
				}
			}
			total += count
		}
		if first < len(cuts)-1 {
			add(cuts[first], hi)
		}
	}
	split(0, len(s), sep)
	return tile(starts, len(lines))
}
