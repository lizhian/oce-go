package retrieval

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

func identifierByte(b byte) bool {
	return b == '_' || b == '$' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
func tokenSpans(re *regexp.Regexp, s string) [][]int {
	matches := re.FindAllStringSubmatchIndex(s, -1)
	return slices.DeleteFunc(matches, func(m []int) bool {
		return m[0] > 0 && identifierByte(s[m[0]-1]) || re != functionCallRE && re != typeIdentifierRE && m[1] < len(s) && identifierByte(s[m[1]])
	})
}
func mask(s string, patterns ...*regexp.Regexp) string {
	b := []byte(s)
	for _, p := range patterns {
		var matches [][]int
		if p == backtickRE {
			matches = p.FindAllStringIndex(s, -1)
		} else {
			matches = tokenSpans(p, s)
		}
		for _, m := range matches {
			for i := m[0]; i < m[1]; i++ {
				b[i] = ' '
			}
		}
	}
	return string(b)
}
func symbols(s string) []string {
	var out []string
	add := func(name string) {
		name = strings.Trim(strings.TrimSpace(name), "\x60")
		if len(name) > 2 && !nonSymbols[name] && !slices.Contains(out, name) && identifierShapeRE.MatchString(name) {
			out = append(out, name)
		}
	}
	for _, m := range backtickRE.FindAllStringSubmatch(s, -1) {
		v := strings.TrimSpace(m[1])
		if idx := strings.LastIndexByte(v, '.'); idx >= 0 && strings.Contains("|"+fileExtensions+"|", "|"+strings.ToLower(v[idx+1:])+"|") {
			continue
		}
		add(v)
	}
	scan := mask(s, backtickRE, pathTokenRE, filenameTokenRE, specialFilenameRE)
	patterns := []*regexp.Regexp{qualifiedIdentifierRE, snakeIdentifierRE, functionCallRE}
	if camelSymbolContextRE.MatchString(s) {
		patterns = append(patterns, camelIdentifierRE, typeIdentifierRE)
	}
	for _, p := range patterns {
		for _, m := range tokenSpans(p, scan) {
			name := scan[m[0]:m[1]]
			if p == typeIdentifierRE {
				name = scan[m[2]:m[3]]
			}
			name, _, _ = strings.Cut(name, "(")
			add(name)
		}
	}
	return out
}

func clauses(query string) []string {
	var parts []string
	masked := mask(query, backtickRE)
	start := 0
	for _, b := range append(clauseBoundaryRE.FindAllStringIndex(masked, -1), []int{len(query), len(query)}) {
		if s := strings.TrimSpace(query[start:b[0]]); s != "" {
			parts = append(parts, tasks(s)...)
		}
		start = b[1]
	}
	if len(parts) < 2 {
		return []string{query}
	}
	return parts
}
func tasks(s string) []string {
	const trim = " \t，,。；;、？?　"
	outside := mask(s, backtickRE)
	connectors := connectorRE.FindAllStringIndex(outside, -1)
	nouns := nounConjunctionRE.FindAllStringIndex(outside, -1)
	var parts []string
	start := 0
	for i, m := range connectors {
		end := len(outside)
		if i+1 < len(connectors) {
			end = connectors[i+1][0]
		}
		left, right := outside[start:m[0]], strings.Trim(outside[m[1]:end], trim)
		if p := contractContinuationRE.FindStringIndex(outside[m[0]:]); p != nil && p[0] == 0 && referenceContractRE.MatchString(left) {
			continue
		}
		if p := flowContinuationRE.FindStringIndex(right); p != nil && p[0] == 0 && (flowRE.MatchString(left) || flowArrowRE.MatchString(left) || flowContinuationContextRE.MatchString(left)) {
			continue
		}
		if slices.ContainsFunc(nouns, func(n []int) bool { return n[0] <= m[0] && m[0] < n[1] }) {
			continue
		}
		if v := strings.Trim(s[start:m[0]], trim); v != "" {
			parts = append(parts, v)
		}
		start = m[1]
	}
	if v := strings.Trim(s[start:], trim); v != "" {
		parts = append(parts, v)
	}
	count := 0
	for _, v := range parts {
		if taskVerbRE.MatchString(mask(v, backtickRE)) {
			count++
		}
	}
	if count < 2 {
		return []string{strings.Trim(s, trim)}
	}
	return parts
}

type decision struct {
	intent, reason string
	hard           bool
}

func classify(query string) decision {
	if strings.IndexFunc(query, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) < 0 {
		return decision{"F", "empty_query", true}
	}
	if len(clauses(query)) >= 2 {
		return decision{"M", "independent_clauses", true}
	}
	outside := mask(query, backtickRE)
	flow := flowRE.MatchString(outside) || flowArrowRE.MatchString(outside)
	usage := usageSiteRE.MatchString(outside)
	if len(symbols(query)) > 0 {
		switch {
		case flow:
			return decision{"C", "symbol_call_chain", true}
		case usage:
			return decision{"U", "symbol_usage_sites", true}
		case referenceContractRE.MatchString(outside):
			return decision{"R", "symbol_api_contract", true}
		case definitionRE.MatchString(outside):
			return decision{"S", "symbol_definition", true}
		default:
			return decision{"S", "bare_symbol_default", false}
		}
	}
	overview, feature := overviewRE.MatchString(outside), featureRE.MatchString(outside)
	path := pathRequestRE.MatchString(outside) || len(tokenSpans(filenameTokenRE, query)) > 0 || len(tokenSpans(specialFilenameRE, query)) > 0 || len(tokenSpans(pathTokenRE, query)) > 0
	switch {
	case usage && !overview && !feature:
		return decision{"U", "usage_sites_without_symbol", false}
	case flow && !overview:
		return decision{"C", "flow_without_symbol", false}
	case path && !feature && !overview:
		return decision{"P", "explicit_path_lookup", true}
	case overview:
		return decision{"O", "system_overview", false}
	case feature:
		return decision{"F", "feature_implementation", false}
	default:
		return decision{"F", "conservative_default", false}
	}
}

// The Go engine would otherwise take "js" before "json" and leave an
// identifier suffix. Upstream's boundary lookahead backtracks in that case.
func init() {
	filenameTokenRE.Longest()
	specialFilenameRE.Longest()
}
