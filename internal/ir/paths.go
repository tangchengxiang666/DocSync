package ir

import "strings"

// PathParamNames returns the placeholders in an HTTP path in positional order.
func PathParamNames(path string) []string {
	var names []string
	for {
		_, tail, found := strings.Cut(path, "{")
		if !found {
			return names
		}
		name, rest, closed := strings.Cut(tail, "}")
		if !closed {
			return names
		}
		if name != "" {
			names = append(names, name)
		}
		path = rest
	}
}

// NormalizeHTTPPath ensures leading slash, collapses duplicate slashes, trims trailing slash except root.
func NormalizeHTTPPath(p string) string {
	if p == "" {
		return "/"
	}
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	return DocumentPath(p)
}

// DocumentPath preserves empty interior segments in an already assembled
// route. Django can distinguish /a//b from /a/b when a capture is optional.
func DocumentPath(p string) string {
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 && strings.HasSuffix(p, "/") {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

// JoinPaths joins Spring-style class and method mapping paths.
func JoinPaths(base, sub string) string {
	if sub == "" {
		return NormalizeHTTPPath(base)
	}
	if base == "" {
		return NormalizeHTTPPath(sub)
	}
	base = strings.TrimSuffix(base, "/")
	if !strings.HasPrefix(sub, "/") {
		sub = "/" + sub
	}
	return NormalizeHTTPPath(base + sub)
}

// EnsurePathParams fills missing path parameters without replacing explicit schemas.
func (ep *Endpoint) EnsurePathParams() {
	seen := map[string]bool{}
	for _, p := range ep.Parameters {
		if p.In == "path" {
			seen[p.Name] = true
		}
	}
	for _, name := range PathParamNames(ep.Path) {
		if !seen[name] {
			seen[name] = true
			ep.Parameters = append(ep.Parameters, Parameter{
				Name: name, In: "path", Required: true, Schema: &Schema{Type: "string"},
			})
		}
	}
}
