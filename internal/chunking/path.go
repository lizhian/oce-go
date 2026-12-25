package chunking

import (
	"path"
	"regexp"
	"strings"
)

func Language(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if lang := extensions[strings.ToLower(path.Ext(name))]; lang != "" {
		return lang
	}
	return extensions[path.Base(name)]
}
func Kind(name, body string) string {
	if strings.IndexByte(body, 0) >= 0 {
		return "binary"
	}
	name = strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	parts := strings.Split(name, "/")
	for _, dir := range parts[:len(parts)-1] {
		if ignoredDirs[dir] || strings.HasSuffix(dir, ".egg-info") {
			return "ignored"
		}
	}
	for _, suffix := range ignoredSuffixes {
		if strings.HasSuffix(name, suffix) {
			return "ignored"
		}
	}
	return "text"
}

var camel = regexp.MustCompile(`([a-z0-9])([A-Z])`)

func PathDocument(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	file := path.Base(name)
	stem, _, _ := strings.Cut(file, ".")
	tokens := []string{name, file, stem}
	normalized := camel.ReplaceAllString(name, "$1 $2")
	tokens = append(tokens, strings.FieldsFunc(strings.ToLower(normalized), func(r rune) bool { return strings.ContainsRune("/._- ", r) })...)
	tokens = append(tokens, semantics[path.Ext(file)])
	seen := map[string]bool{}
	var out []string
	for _, v := range tokens {
		if v != "" && !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	return strings.Join(out, " ")
}

func ChunkType(lang string) string {
	if grammars[lang] != "" {
		return "ast"
	}
	switch lang {
	case "jsp", "vue", "svelte", "markdown":
		return lang
	}
	return "recursive"
}
