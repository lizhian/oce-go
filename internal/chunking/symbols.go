// Endpoint and declaration patterns from OCE symbol_extractor.py.
package chunking

import "regexp"

var endpoints = []*regexp.Regexp{
	regexp.MustCompile("(?ms)#\\[(?:tauri::command|pytauri::command)[^\\]]*\\]\\s*(?:pub(?:\\([^)]*\\))?\\s+)?(?:async\\s+)?fn\\s+([A-Za-z_][A-Za-z0-9_]*)\\b"),
	regexp.MustCompile("(?m)@(?:app|router)\\.(?:get|post|put|patch|delete|websocket)\\([^\\n]*\\)\\s*(?:async\\s+)?def\\s+([A-Za-z_][A-Za-z0-9_]*)\\b"),
	regexp.MustCompile("(?m)@(?:Get|Post|Put|Patch|Delete|Controller)\\([^\\n]*\\)\\s*(?:async\\s+)?(?:function\\s+)?([A-Za-z_$][A-Za-z0-9_$]*)\\b"),
}
var definitions = []*regexp.Regexp{
	regexp.MustCompile("(?m)^\\s*(?:pub(?:\\([^)]*\\))?\\s+)?(?:async\\s+)?(?:fn|struct|enum|trait|type|const|static)\\s+([A-Za-z_][A-Za-z0-9_]*)\\b"),
	regexp.MustCompile("(?m)^\\s*(?:async\\s+)?(?:def|class)\\s+([A-Za-z_][A-Za-z0-9_]*)\\b"),
	regexp.MustCompile("(?m)^\\s*(?:export\\s+)?(?:async\\s+)?(?:default\\s+)?(?:function|class|interface|type|enum)\\s+([A-Za-z_$][A-Za-z0-9_$]*)\\b"),
	regexp.MustCompile("(?m)^\\s*(?:export\\s+)?(?:const|let|var)\\s+([A-Za-z_$][A-Za-z0-9_$]*)\\s*="),
}

// Symbols maps each declared identifier to whether it is an API endpoint.
func Symbols(src string) map[string]bool {
	out := map[string]bool{}
	for kind, patterns := range [][]*regexp.Regexp{definitions, endpoints} {
		for _, p := range patterns {
			for _, m := range p.FindAllStringSubmatch(src, -1) {
				if len(m[1]) >= 2 {
					out[m[1]] = kind == 1
				}
			}
		}
	}
	return out
}
