package aspnet

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

type routeTemplate struct {
	paths    []string
	params   []ir.Parameter
	patterns map[string]string
}

var routeToken = regexp.MustCompile(`(?i)\[\[|\]\]|\[(?:controller|action)\]`)

func declarationAttributes(lines []string, index int) string {
	start := index
	for start > 0 {
		line := strings.TrimSpace(lines[start-1])
		if line != "" && !strings.HasPrefix(line, "//") && !(strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]")) {
			break
		}
		start--
	}
	var attrs []string
	for _, line := range lines[start : index+1] {
		if line = strings.TrimSpace(line); strings.HasPrefix(line, "[") {
			attrs = append(attrs, line)
		}
	}
	return strings.Join(attrs, " ")
}

func routeAttribute(attrs string) string {
	if m := reClassRoute.FindStringSubmatch(attrs); m != nil {
		return m[1]
	}
	return ""
}

// ActionName may appear before or after the HTTP attribute.
func routeActionName(handler, sig string, preceding []string) string {
	if m := reActionAlias.FindStringSubmatch(sig); m != nil {
		return m[1]
	}
	for i := len(preceding) - 1; i >= 0; i-- {
		line := strings.TrimSpace(preceding[i])
		if !strings.HasPrefix(line, "[") || !strings.HasSuffix(line, "]") {
			break
		}
		if m := reActionAlias.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return strings.TrimSuffix(handler, "Async")
}

func actionTemplate(prefix, route, controller, action string) routeTemplate {
	if strings.HasPrefix(route, "/") || strings.HasPrefix(route, "~/") {
		prefix = ""
		route = strings.TrimPrefix(route, "~")
	}
	path := routeToken.ReplaceAllStringFunc(ir.JoinPaths(prefix, route), func(token string) string {
		switch strings.ToLower(token) {
		case "[controller]":
			return strings.TrimSuffix(controller, "Controller")
		case "[action]":
			return action
		default:
			return token[:1]
		}
	})
	return parseRouteTemplate(path)
}

// Parse the name and constraints together so a regex quantifier like {{3}}
// cannot terminate the placeholder early or leak into the exported path.
func parseRouteTemplate(raw string) routeTemplate {
	const maxVariants = 64
	t := routeTemplate{paths: []string{""}}
	for {
		literal, rest, ok := strings.Cut(raw, "{")
		if !ok {
			break
		}
		end := pathnorm.ConstraintEnd(rest, '{', '}')
		if end < 0 {
			break
		}
		token := rest[:end]
		raw = rest[end+1:]
		optional := strings.HasSuffix(token, "?")
		token = strings.TrimSuffix(token, "?")
		name, constraint, _ := strings.Cut(token, ":")
		name = strings.TrimLeft(name, "*")
		schema := &ir.Schema{Type: "string"}
		switch strings.ToLower(strings.TrimSpace(constraint)) {
		case "int", "long", "short", "byte", "uint", "ulong":
			schema.Type = "integer"
		case "float", "double", "decimal":
			schema.Type = "number"
		case "bool":
			schema.Type = "boolean"
		default:
			if strings.HasPrefix(constraint, "regex(") && strings.HasSuffix(constraint, ")") {
				if t.patterns == nil {
					t.patterns = map[string]string{}
				}
				t.patterns[name] = regexEscapes.Replace(constraint[len("regex(") : len(constraint)-1])
			}
		}
		t.params = append(t.params, ir.Parameter{Name: name, In: "path", Required: true, Schema: schema})
		n := len(t.paths)
		for i, base := range t.paths {
			prefix := base + literal
			t.paths[i] = prefix + "{" + name + "}"
			if optional && n < maxVariants {
				t.paths = append(t.paths, strings.TrimSuffix(strings.TrimSuffix(prefix, "."), "/"))
			}
		}
	}
	for i, path := range t.paths {
		t.paths[i] = ir.NormalizeHTTPPath(path + raw)
	}
	return t
}

var regexEscapes = strings.NewReplacer(`\\`, `\`, "{{", "{", "}}", "}", "[[", "[", "]]", "]")

// An omitted segment must not leave a required [FromRoute] parameter behind.
func withoutMissingParams(ep ir.Endpoint, path string) ir.Endpoint {
	params := ep.Parameters
	ep.Path = path
	ep.Parameters = nil
	for _, p := range params {
		if p.In != "path" || strings.Contains(path, "{"+p.Name+"}") {
			ep.Parameters = append(ep.Parameters, p)
		}
	}
	return ep
}
