package express

import (
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Read only the path argument. The caller validates the following delimiter
// so a string prefix of a computed expression never becomes an endpoint.
func routePaths(src string, start int) ([]string, int) {
	seen := map[string]bool{}
	var paths []string
	var read func(string, int, int) int
	read = func(s string, pos, depth int) int {
		pos = skipJSWhitespaceAndComments(s, pos)
		if depth > 32 || pos >= len(s) {
			return -1
		}
		switch s[pos] {
		case '[':
			first := len(paths)
			end := scanJSList(s, pos+1, func(part string) {
				read(part, 0, depth+1)
			})
			if end < 0 || s[end] != ']' {
				return -1
			}
			next := skipJSWhitespaceAndComments(s, end+1)
			// A nested array followed by a call or index is a computed
			// expression. Its literals cannot be treated as route paths.
			if depth > 0 && next != len(s) {
				for _, path := range paths[first:] {
					delete(seen, path)
				}
				paths = paths[:first]
				return -1
			}
			return next
		case '"', '\'', '`':
			quote := s[pos]
			for i := pos + 1; i < len(s); i++ {
				if s[i] == '\\' {
					i++
					continue
				}
				if s[i] != quote {
					continue
				}
				literal := s[pos+1 : i]
				next := skipJSWhitespaceAndComments(s, i+1)
				if depth > 0 && next != len(s) {
					return -1
				}
				if quote == '`' && strings.Contains(literal, "${") {
					return -1
				}
				if literal != "" && !seen[literal] {
					paths = append(paths, literal)
					seen[literal] = true
				}
				return next
			}
		}
		return -1
	}
	next := read(src, start, 0)
	if next < 0 {
		return nil, 0
	}
	return paths, next
}

// Parse the shared handler once. Template expansion binds path parameters
// independently for every combination of mount prefix and route.
func appendRoutes(out []ir.Endpoint, ep ir.Endpoint, prefixes, paths []string) []ir.Endpoint {
	for _, prefix := range prefixes {
		for _, path := range paths {
			ep.Path = ir.JoinPaths(prefix, path)
			out = append(out, ep)
		}
	}
	return out
}
