package diff

import (
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// FilterRules mirrors config rules without importing internal/config.
type FilterRules struct {
	IgnorePaths       []string
	IgnoreEndpoints   []string
	IgnoreFields      []string
	IgnoreZombies     bool
	SeverityOverrides map[string]string
}

// IsZero reports whether no rules are configured.
func (r FilterRules) IsZero() bool {
	return len(r.IgnorePaths) == 0 && len(r.IgnoreEndpoints) == 0 &&
		len(r.IgnoreFields) == 0 && !r.IgnoreZombies && len(r.SeverityOverrides) == 0
}

// ApplyRules filters drift and recalculates report statistics.
func ApplyRules(report *Report, rules FilterRules) *Report {
	if report == nil {
		return &Report{}
	}
	out := &Report{
		Mode: report.Mode, BaseRef: report.BaseRef, HeadRef: report.HeadRef,
		CheckedEndpoints: report.CheckedEndpoints,
	}
	for _, ep := range report.Endpoints {
		if endpointIgnored(ep, rules) {
			continue
		}
		var items []DriftItem
		for _, it := range ep.Items {
			if rules.IgnoreZombies && it.Severity == SeverityZombie {
				continue
			}
			if fieldIgnored(it.Path, rules.IgnoreFields) {
				continue
			}
			if skip, it2 := applySeverityOverride(it, rules.SeverityOverrides); skip {
				continue
			} else {
				it = it2
			}
			items = append(items, it)
		}
		if len(items) == 0 {
			continue
		}
		sev := filterMaxSeverity(items)
		out.Endpoints = append(out.Endpoints, EndpointDrift{
			Method: ep.Method, Path: ep.Path, Severity: sev,
			SourceFile: ep.SourceFile, Line: ep.Line, Items: items,
		})
	}
	recalcCounts(out)
	sortDrifts(out.Endpoints)
	return out
}

func endpointIgnored(ep EndpointDrift, rules FilterRules) bool {
	path := ir.NormalizeHTTPPath(ep.Path)
	tmpl := TemplatePath(path)
	for _, p := range rules.IgnorePaths {
		if MatchPathPattern(p, path) || MatchPathPattern(p, tmpl) {
			return true
		}
	}
	method := strings.ToUpper(strings.TrimSpace(ep.Method))
	for _, raw := range rules.IgnoreEndpoints {
		m, p, ok := parseEndpointPattern(raw)
		if !ok {
			continue
		}
		tmplPath := TemplatePath(path)
		tmplPat := TemplatePath(ir.NormalizeHTTPPath(p))
		if strings.EqualFold(m, method) && (MatchPathPattern(p, path) || MatchPathPattern(p, tmplPath) ||
			ir.NormalizeHTTPPath(p) == path || tmplPat == tmplPath) {
			return true
		}
	}
	return false
}

func parseEndpointPattern(s string) (method, path string, ok bool) {
	fields := strings.Fields(strings.TrimSpace(s))
	if len(fields) < 2 {
		return "", "", false
	}
	method = fields[0]
	path = ir.NormalizeHTTPPath(strings.Join(fields[1:], " "))
	return method, path, true
}

func applySeverityOverride(it DriftItem, overrides map[string]string) (skip bool, out DriftItem) {
	out = it
	if overrides == nil {
		return false, out
	}
	v, ok := overrides[string(it.ChangeType)]
	if !ok {
		return false, out
	}
	switch v {
	case "ignore":
		return true, out
	case "breaking":
		out.Severity = SeverityBreaking
	case "warning":
		out.Severity = SeverityWarning
	}
	return false, out
}

func filterMaxSeverity(items []DriftItem) Severity {
	var sev Severity
	for _, it := range items {
		sev = filterHigherSeverity(sev, it.Severity)
	}
	return sev
}

func filterHigherSeverity(a, b Severity) Severity {
	rank := func(s Severity) int {
		switch s {
		case SeverityBreaking:
			return 3
		case SeverityWarning:
			return 2
		case SeverityZombie:
			return 1
		default:
			return 0
		}
	}
	if rank(b) > rank(a) {
		return b
	}
	return a
}

func recalcCounts(rep *Report) {
	rep.DriftedEndpoints = len(rep.Endpoints)
	rep.BreakingCount = 0
	rep.WarningCount = 0
	rep.ZombieCount = 0
	for _, ep := range rep.Endpoints {
		switch ep.Severity {
		case SeverityBreaking:
			rep.BreakingCount++
		case SeverityWarning:
			rep.WarningCount++
		case SeverityZombie:
			rep.ZombieCount++
		}
	}
}

// MatchPathPattern matches HTTP path patterns with * and ** wildcards.
func MatchPathPattern(pattern, target string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	target = ir.NormalizeHTTPPath(target)
	if !strings.HasPrefix(pattern, "/") {
		pattern = "/" + pattern
	}
	pSegs := splitPathSegments(pattern)
	tSegs := splitPathSegments(target)
	return matchPathSegs(pSegs, tSegs, 0, 0)
}

func splitPathSegments(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

func matchPathSegs(p, t []string, pi, ti int) bool {
	for pi < len(p) {
		seg := p[pi]
		if seg == "**" {
			if pi == len(p)-1 {
				return true
			}
			for j := ti; j <= len(t); j++ {
				if matchPathSegs(p, t, pi+1, j) {
					return true
				}
			}
			return false
		}
		if ti >= len(t) {
			return false
		}
		if seg == "*" || seg == t[ti] {
			pi++
			ti++
			continue
		}
		if strings.Contains(seg, "*") {
			if matchSegmentGlob(seg, t[ti]) {
				pi++
				ti++
				continue
			}
			return false
		}
		return false
	}
	return ti == len(t)
}

func matchSegmentGlob(pattern, seg string) bool {
	for strings.HasSuffix(pattern, "**") {
		pattern = strings.TrimSuffix(pattern, "*")
	}
	i, pi := 0, 0
	for pi < len(pattern) {
		if pattern[pi] == '*' {
			pi++
			rest := pattern[pi:]
			for j := i; j <= len(seg); j++ {
				if matchSegmentGlob(rest, seg[j:]) {
					return true
				}
			}
			return rest == ""
		}
		if i >= len(seg) || pattern[pi] != seg[i] {
			return false
		}
		pi++
		i++
	}
	return i == len(seg)
}

// fieldIgnored checks ignore_fields patterns against a drift item path.
func fieldIgnored(path string, patterns []string) bool {
	for _, pat := range patterns {
		if matchFieldPattern(pat, path) {
			return true
		}
	}
	return false
}

func matchFieldPattern(pattern, target string) bool {
	pattern = strings.TrimSpace(pattern)
	target = strings.TrimSpace(target)
	if pattern == target {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:]
		if strings.HasSuffix(target, suffix) {
			return true
		}
		if target == strings.TrimPrefix(suffix, ".") {
			return true
		}
	}
	if strings.Contains(pattern, "*") {
		return matchFieldGlob(pattern, target)
	}
	return false
}

func matchFieldGlob(pattern, target string) bool {
	// tokenize on . but keep [] suffixes attached
	pParts := strings.Split(pattern, ".")
	tParts := strings.Split(target, ".")
	return matchFieldParts(pParts, tParts, 0, 0)
}

func matchFieldParts(p, t []string, pi, ti int) bool {
	for pi < len(p) {
		seg := p[pi]
		if seg == "**" {
			if pi == len(p)-1 {
				return true
			}
			for j := ti; j <= len(t); j++ {
				if matchFieldParts(p, t, pi+1, j) {
					return true
				}
			}
			return false
		}
		if ti >= len(t) {
			return false
		}
		if seg == "*" || seg == t[ti] {
			pi++
			ti++
			continue
		}
		if strings.Contains(seg, "*") || strings.Contains(seg, "[]") {
			if matchFieldSegGlob(seg, t[ti]) {
				pi++
				ti++
				continue
			}
			return false
		}
		if seg != t[ti] {
			return false
		}
		pi++
		ti++
	}
	return ti == len(t)
}

func matchFieldSegGlob(pattern, seg string) bool {
	pi, si := 0, 0
	for pi < len(pattern) {
		if pattern[pi] == '*' {
			pi++
			for end := 0; end <= len(seg)-si; end++ {
				if matchFieldSegGlob(pattern[pi:], seg[si+end:]) {
					return true
				}
			}
			return pi == len(pattern) && si == len(seg)
		}
		if si >= len(seg) || pattern[pi] != seg[si] {
			return false
		}
		pi++
		si++
	}
	return si == len(seg)
}