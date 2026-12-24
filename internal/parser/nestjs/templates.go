package nestjs

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

var routeToken = regexp.MustCompile(`:\w+|\{\*\w+\}|\*\w+`)

// OpenAPI path parameters must be required. Emit optional segments as separate
// paths, preferring an explicit handler over a shorter inferred variant.
func expandRouteTemplates(routes []methodRoute) []methodRoute {
	var variants []methodRoute
	for i := range routes {
		paths, patterns := routeTemplates(routes[i].path)
		routes[i].patterns = patterns
		routes[i].path = paths[0]
		for _, path := range paths[1:] {
			r := routes[i]
			r.path = path
			variants = append(variants, r)
		}
	}
	return append(routes, variants...)
}

func routeTemplates(raw string) ([]string, map[string]string) {
	const maxVariants = 64 // Bound expansion for many independent optional segments.
	raw = strings.ReplaceAll(raw, `\\`, `\`)
	paths := []string{""}
	var patterns map[string]string
	for {
		pos := routeToken.FindStringIndex(raw)
		if pos == nil {
			break
		}
		literal, token := raw[:pos[0]], raw[pos[0]:pos[1]]
		raw = raw[pos[1]:]
		name := strings.Trim(token, ":*{}")
		optional := token[0] == '{'
		if token[0] == ':' && strings.HasPrefix(raw, "(") {
			if end := constraintEnd(raw); end > 0 {
				if patterns == nil {
					patterns = make(map[string]string)
				}
				patterns[name] = raw[1:end]
				raw = raw[end+1:]
			}
		}
		if strings.HasPrefix(raw, "?") {
			optional = true
			raw = raw[1:]
		}
		count := len(paths)
		for i, p := range paths {
			prefix := p + literal
			paths[i] = prefix + "{" + name + "}"
			if optional && count < maxVariants {
				paths = append(paths, strings.TrimSuffix(prefix, "/"))
			}
		}
	}
	for i := range paths {
		paths[i] = ir.NormalizeHTTPPath(paths[i] + raw)
	}
	return paths, patterns
}

// A constraint can contain groups, escaped parentheses and character classes.
func constraintEnd(s string) int {
	depth := 0
	inClass := false
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\':
			i++
		case inClass:
			inClass = s[i] != ']'
		case s[i] == '[':
			inClass = true
		case s[i] == '(':
			depth++
		case s[i] == ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
