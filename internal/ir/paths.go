package ir

import "strings"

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