package pathnorm

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

var routeToken = regexp.MustCompile(`\{[/.~-][:*]\w+\}|:\w+|\{\*\w+\}|\*\w+`)

// JSTemplates converts Express and NestJS parameter syntax to OpenAPI.
// The first template contains all segments. Shorter variants follow it.
func JSTemplates(raw string) ([]string, map[string]string) {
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
		// /docs/{*path} can match /docs/ but not /docs. Only a separator
		// inside the group, as in /docs{/*path}, makes the parent routable.
		optional := token[0] == '{' && token[1] != '*'
		separator := ""
		if optional {
			// Express 5 groups the separator with the optional parameter,
			// for example /users{/:id} or /files/:file{.:ext}.
			separator, token = token[1:2], token[2:len(token)-1]
		}
		name := strings.Trim(token, ":*{}")
		if token[0] == ':' && strings.HasPrefix(raw, "(") {
			if end := ConstraintEnd(raw[1:], '(', ')'); end >= 0 {
				if patterns == nil {
					patterns = make(map[string]string)
				}
				patterns[name] = raw[1 : end+1]
				raw = raw[end+2:]
			}
		}
		if strings.HasPrefix(raw, "?") {
			optional = true
			raw = raw[1:]
		}
		count := len(paths)
		for i, p := range paths {
			prefix := p + literal
			paths[i] = prefix + separator + "{" + name + "}"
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

// ConstraintEnd locates the closing delimiter of a route regex, ignoring
// escaped delimiters and character classes. Start just after the opening byte.
func ConstraintEnd(s string, open, close byte) int {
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
		case s[i] == open:
			depth++
		case s[i] == close:
			if depth == 0 {
				return i
			}
			depth--
		}
	}
	return -1
}

// BindPathParams fills omitted parameters and keeps regexes on string schemas.
func BindPathParams(ep *ir.Endpoint, patterns map[string]string) {
	ep.EnsurePathParams()
	for _, p := range ep.Parameters {
		if pattern := patterns[p.Name]; p.In == "path" && pattern != "" && p.Schema != nil && p.Schema.Type == "string" {
			p.Schema.Pattern = pattern
		}
	}
}
