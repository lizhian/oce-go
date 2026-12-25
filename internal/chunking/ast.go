package chunking

import (
	"regexp"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

type window struct {
	nodes []*sitter.Node
	size  int
}

func (c Chunker) ast(src string, lines []string, lang string, grammar *sitter.Language) []span {
	if grammar == nil {
		return nil
	}
	p := sitter.NewParser()
	defer p.Close()
	if p.SetLanguage(grammar) != nil {
		return nil
	}
	code := []byte(src)
	tree := p.Parse(code, nil)
	if tree == nil {
		return nil
	}
	defer tree.Close()
	root := tree.RootNode()
	// Upstream uses non-whitespace UTF-8 bytes, not rune counts, to size nodes.
	sizes := make([]int, len(code)+1)
	for j, b := range code {
		sizes[j+1] = sizes[j]
		if b != ' ' && (b < 9 || b > 13) {
			sizes[j+1]++
		}
	}
	size := func(n *sitter.Node) int { return sizes[n.EndByte()] - sizes[n.StartByte()] }
	budget := c.Settings.ASTMaxSize
	var partition func(*sitter.Node, int) []window
	partition = func(parent *sitter.Node, depth int) []window {
		var result []window
		var current window
		flush := func() {
			if current.size != 0 || len(current.nodes) > 0 {
				result = append(result, current)
				current = window{}
			}
		}
		for j := uint(0); j < parent.ChildCount(); j++ {
			n := parent.Child(j)
			count := size(n)
			separate := depth == 0 && (lang == "jsx" || lang == "tsx") && reactComponent(n, code)
			if separate || current.size+count > budget {
				flush()
			}
			if count > budget && n.ChildCount() > 0 && depth < 128 && !(count <= max(budget, 4020) && hasBody(n)) {
				var merged []window
				for _, child := range partition(n, depth+1) {
					if last := len(merged) - 1; last >= 0 && merged[last].size+child.size <= budget {
						merged[last].nodes = append(merged[last].nodes, child.nodes...)
						merged[last].size += child.size
					} else {
						merged = append(merged, child)
					}
				}
				result = append(result, merged...)
				continue
			}
			current.nodes = append(current.nodes, n)
			current.size += count
			if separate || count > budget {
				flush()
			}
		}
		flush()
		return result
	}
	var windows []window
	if size(root) <= budget && lang != "jsx" && lang != "tsx" {
		windows = []window{{[]*sitter.Node{root}, size(root)}}
	} else {
		windows = partition(root, 0)
	}
	var ranges []span
	for i, w := range windows {
		first, last := w.nodes[0], w.nodes[len(w.nodes)-1]
		if n := c.Settings.ASTOverlap; n > 0 {
			if i > 0 {
				prev := windows[i-1].nodes
				first = prev[max(0, len(prev)-n)]
			}
			if i+1 < len(windows) {
				next := windows[i+1].nodes
				last = next[min(len(next), n)-1]
			}
		}
		lo := int(first.StartPosition().Row)
		end := last.EndPosition()
		hi := int(end.Row) + 1
		if end.Column == 0 && hi-1 > lo {
			hi--
		}
		if lo >= len(lines) {
			continue
		}
		r := trim(lines, span{lo, min(hi, len(lines))})
		if n := len(ranges); n > 0 {
			prev := &ranges[n-1]
			if r.hi <= prev.hi {
				continue
			}
			if length(text(lines, *prev)) < 300 || length(text(lines, r)) < 300 {
				prev.hi = r.hi
				continue
			}
		}
		ranges = append(ranges, r)
	}
	return ranges
}
func hasBody(n *sitter.Node) bool {
	for _, field := range []string{"body", "block", "declaration_list", "field_declaration_list"} {
		if n.ChildByFieldName(field) != nil {
			return true
		}
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		kind := n.NamedChild(i).Kind()
		switch kind {
		case "block", "statements", "statement_block":
			return true
		}
		for _, suffix := range []string{"_body", "_block", "_statements", "_declaration_list"} {
			if strings.HasSuffix(kind, suffix) {
				return true
			}
		}
	}
	return false
}

var pascal = regexp.MustCompile(`^(?:(?:async\s+)?function|class|const|let|var)\s+[A-Z][A-Za-z0-9_$]*\b`)

func reactComponent(n *sitter.Node, src []byte) bool {
	switch n.Kind() {
	case "export_statement":
		for i := uint(0); i < n.NamedChildCount(); i++ {
			if reactComponent(n.NamedChild(i), src) {
				return true
			}
		}
		return false
	case "class_declaration", "function_declaration", "lexical_declaration", "variable_declaration":
	default:
		return false
	}
	if !pascal.Match(src[n.StartByte():n.EndByte()]) {
		return false
	}
	stack := []*sitter.Node{n}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch cur.Kind() {
		case "jsx_element", "jsx_fragment", "jsx_self_closing_element":
			return true
		}
		for i := uint(0); i < cur.NamedChildCount(); i++ {
			stack = append(stack, cur.NamedChild(i))
		}
	}
	return false
}
