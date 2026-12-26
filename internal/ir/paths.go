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

// WithDocumentNames only matches synthetic placeholders. A real parameter
// rename must remain visible to the diff engine.
func (ep Endpoint) WithDocumentNames(doc *Endpoint) Endpoint {
	if doc == nil || len(ep.SyntheticPathNames) == 0 || doc.Path == ep.Path {
		return ep
	}
	oldNames, newNames := PathParamNames(ep.Path), PathParamNames(doc.Path)
	if len(oldNames) != len(newNames) {
		return ep
	}
	names := map[string]string{}
	var pairs []string
	for i, old := range oldNames {
		if ep.SyntheticPathNames[old] && old != newNames[i] {
			names[old] = newNames[i]
			pairs = append(pairs, "{"+old+"}", "{"+newNames[i]+"}")
		}
	}
	if len(pairs) == 0 {
		return ep
	}
	ep.Path = strings.NewReplacer(pairs...).Replace(ep.Path)
	ep.Parameters = append([]Parameter(nil), ep.Parameters...)
	for i, p := range ep.Parameters {
		if p.In == "path" && names[p.Name] != "" {
			ep.Parameters[i].Name = names[p.Name]
		}
	}
	return ep
}
