package chunking

import (
	"regexp"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

var heading = regexp.MustCompile(`^#{1,3} `)
var rule = regexp.MustCompile(`^(?:\*{3,}|-{3,}|_{3,})$`)

func fence(line string) bool {
	return strings.HasPrefix(line, "~~~") || strings.HasPrefix(line, "\x60\x60\x60")
}

// Mirror the structural splitter's body boundaries, then reclaim a heading
// immediately above a body. A fence stays with the text introducing it.
func markdown(lines []string) []span {
	var starts []int
	claim := func(i int) {
		prev := i - 1
		for prev >= 0 && strings.TrimSpace(lines[prev]) == "" {
			prev--
		}
		if prev >= 0 && strings.HasPrefix(strings.TrimSpace(lines[prev]), "#") {
			i = prev
		}
		if !fence(strings.TrimSpace(lines[i])) {
			starts = append(starts, i)
		}
	}
	body := false
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		switch {
		case heading.MatchString(line) || rule.MatchString(line):
			body = false
		case fence(line):
			open := i
			i++
			for i < len(lines) && !fence(lines[i]) {
				i++
			}
			if i < len(lines) {
				claim(open)
			}
			body = false
		case !body && strings.TrimSpace(line) != "":
			claim(i)
			body = true
		}
	}
	if len(starts) == 0 {
		return nil
	}
	// Fold the preamble into the first section, then merge short sections forward.
	starts[0] = 0
	var out []span
	from, total := 0, 0
	for _, part := range tile(starts, len(lines)) {
		for _, s := range lines[part.lo:part.hi] {
			total += length(s) + 1
		}
		if total >= 700 {
			out = append(out, span{from, part.hi})
			from = part.hi
			total = 0
		}
	}
	if len(out) == 0 {
		return []span{{0, len(lines)}}
	}
	out[len(out)-1].hi = len(lines)
	return out
}

var section = regexp.MustCompile(`(?i)<\s*(/)?\s*(template|script|style)\b[^>]*>`)

func component(lines []string, lang string) []span {
	var primary, styles []span
	var tag string
	depth, start := 0, 0
	excluded := make([]bool, len(lines))
	content := strings.Join(lines, "\n")
	row, prev := 0, 0
	for _, m := range section.FindAllStringSubmatchIndex(content, -1) {
		row += strings.Count(content[prev:m[0]], "\n")
		pos := row
		row += strings.Count(content[m[0]:m[1]], "\n")
		prev = m[1]
		name := strings.ToLower(content[m[4]:m[5]])
		closing := m[2] >= 0
		if tag == "" {
			if !closing {
				tag = name
				start = pos
				depth = 1
			}
			continue
		}
		if tag != name {
			continue
		}
		if !closing {
			if name == "template" {
				depth++
			}
			continue
		}
		depth--
		if depth != 0 {
			continue
		}
		r := span{start, row + 1}
		if tag == "style" {
			styles = append(styles, r)
		} else if lang == "vue" || tag == "script" {
			primary = append(primary, r)
		}
		if tag != "template" {
			for i := r.lo; i < r.hi; i++ {
				excluded[i] = true
			}
		}
		tag = ""
	}
	if tag != "" {
		return nil
	}
	if lang == "svelte" {
		for i := 0; i < len(lines); {
			if excluded[i] || strings.TrimSpace(lines[i]) == "" {
				i++
				continue
			}
			j := i + 1
			for j < len(lines) && !excluded[j] {
				j++
			}
			primary = append(primary, trim(lines, span{i, j}))
			i = j
		}
	}
	if len(primary) > 1 {
		both := primary[0]
		for _, r := range primary[1:] {
			both.lo = min(both.lo, r.lo)
			both.hi = max(both.hi, r.hi)
		}
		crosses := slices.ContainsFunc(styles, func(s span) bool { return s.lo < both.hi && s.hi > both.lo })
		if !crosses && length(text(lines, both)) <= 6000 {
			primary = []span{both}
		}
	}
	out := append(primary, styles...)
	slices.SortFunc(out, func(a, b span) int { return a.lo - b.lo })
	return out
}

var jspCode = regexp.MustCompile(`(?is)<%.*?%>|<jsp:(?:scriptlet|expression|declaration)\b[^>]*>.*?</jsp:(?:scriptlet|expression|declaration)\s*>`)

func (c Chunker) jsp(lines []string) []span {
	lang := c.Languages["html"]
	if lang == nil {
		return nil
	}
	masked := jspCode.ReplaceAllStringFunc(strings.Join(lines, "\n"), func(s string) string {
		start, end := 0, len(s)
		if !strings.HasPrefix(s, "<%") {
			start = strings.IndexByte(s, '>') + 1
			end = strings.LastIndexByte(s, '<')
		}
		return s[:start] + strings.Map(func(r rune) rune {
			if r == '\n' {
				return r
			}
			return ' '
		}, s[start:end]) + s[end:]
	})
	p := sitter.NewParser()
	defer p.Close()
	if p.SetLanguage(lang) != nil {
		return nil
	}
	data := []byte(masked)
	tree := p.Parse(data, nil)
	if tree == nil {
		return nil
	}
	defer tree.Close()
	root := tree.RootNode()
	tagName := func(n *sitter.Node) string {
		if n.NamedChildCount() == 0 {
			return ""
		}
		tag := n.NamedChild(0)
		if tag.NamedChildCount() == 0 {
			return ""
		}
		return strings.ToLower(tag.NamedChild(0).Utf8Text(data))
	}
	children := func(n *sitter.Node) []*sitter.Node {
		var result []*sitter.Node
		for i := uint(0); i < n.NamedChildCount(); i++ {
			child := n.NamedChild(i)
			switch child.Kind() {
			case "element", "style_element", "script_element":
				result = append(result, child)
			}
		}
		return result
	}
	top := children(root)
	if len(top) == 0 {
		return nil
	}
	stack := slices.Clone(top)
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		kids := children(node)
		if tagName(node) == "body" && len(kids) > 0 {
			top = kids
			break
		}
		if len(top) == 1 && (tagName(node) == "html" || tagName(node) == "jsp:root") && len(kids) > 1 {
			top = kids
		}
		stack = append(stack, kids...)
	}
	var starts []int
	for _, node := range top[1:] {
		starts = append(starts, int(node.StartPosition().Row))
	}
	return tile(starts, len(lines))
}
