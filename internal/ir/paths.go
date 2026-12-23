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
