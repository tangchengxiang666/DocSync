package fastapi

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/mounts"
	"github.com/tangchengxiang666/DocSync/internal/parser/pymounts"
)

var dependencyDef = regexp.MustCompile(`(?m)^(?:async\s+)?def\s+(\w+)\s*\(`)

var (
	dependencyClass = regexp.MustCompile(`(?m)^class\s+(\w+)(?:\s*\([^\n]*\))?\s*:`)
	constructor     = regexp.MustCompile(`(?m)^[ \t]+def\s+__init__\s*\(`)
	keyDeclaration  = regexp.MustCompile(`(?m)^(\w+)(?:\s*:\s*[\w.]+)?\s*=\s*(?:\w+\.)*APIKeyHeader\s*\(`)
	inlineKeyHeader = regexp.MustCompile(`^(?:\w+\.)*APIKeyHeader\s*\(`)
)

type dependencyIndex struct {
	imports map[string]pymounts.Imports
	byName  map[string][]mounts.Node
	params  map[mounts.Node][]string
	keys    map[mounts.Node]ir.APIKeyHeader
}

func indexDependencies(sources map[string]string) dependencyIndex {
	d := dependencyIndex{
		imports: map[string]pymounts.Imports{},
		byName:  map[string][]mounts.Node{},
		params:  map[mounts.Node][]string{},
		keys:    map[mounts.Node]ir.APIKeyHeader{},
	}
	for file, src := range sources {
		d.imports[file] = pymounts.ParseImports(src)
		for _, m := range dependencyClass.FindAllStringSubmatchIndex(src, -1) {
			body := extractIndentedBlock(src, m[1])
			ctor := constructor.FindStringIndex(body)
			if ctor == nil {
				continue
			}
			sig, _ := readBalanced(body, ctor[1]-1)
			if len(sig) < 2 {
				continue
			}
			params := splitParamsAware(sig[1 : len(sig)-1])
			if len(params) > 0 { // Python supplies the instance.
				params = params[1:]
			}
			n := mounts.Node{File: file, Name: src[m[2]:m[3]]}
			d.byName[n.Name] = append(d.byName[n.Name], n)
			d.params[n] = params
		}
		for _, m := range keyDeclaration.FindAllStringSubmatchIndex(src, -1) {
			key := headerScheme(src, m[1]-1)
			if key.Name == "" {
				continue
			}
			n := mounts.Node{File: file, Name: src[m[2]:m[3]]}
			d.byName[n.Name] = append(d.byName[n.Name], n)
			d.keys[n] = key
		}
		for _, m := range dependencyDef.FindAllStringSubmatchIndex(src, -1) {
			node := mounts.Node{File: file, Name: src[m[2]:m[3]]}
			sig, _ := readBalanced(src, m[1]-1)
			if len(sig) < 2 || !strings.HasSuffix(sig, ")") {
				continue
			}
			if _, ok := d.params[node]; !ok {
				d.byName[node.Name] = append(d.byName[node.Name], node)
			}
			d.params[node] = splitParamsAware(sig[1 : len(sig)-1])
		}
	}
	return d
}

func headerScheme(src string, open int) ir.APIKeyHeader {
	call, _ := readBalanced(src, open)
	if len(call) < 2 {
		return ir.APIKeyHeader{}
	}
	args := call[1 : len(call)-1]
	key := ir.APIKeyHeader{Scheme: "APIKeyHeader", Optional: keywordValue(args, "auto_error") == "False"}
	// Only literal names can be exported safely as security metadata.
	for _, part := range splitParamsAware(args) {
		k, v, ok := cutTopLevel(part, '=')
		v = strings.TrimSpace(v)
		if !ok || len(v) < 2 || (v[0] != '"' && v[0] != '\'') || v[len(v)-1] != v[0] {
			continue
		}
		value := v[1 : len(v)-1]
		switch strings.TrimSpace(k) {
		case "name":
			key.Name = value
		case "scheme_name":
			if value != "" {
				key.Scheme = value
			}
		}
	}
	return key
}

func dependencyCall(param string) []int {
	m := bindingCall.FindStringSubmatchIndex(param)
	if m == nil {
		return nil
	}
	if kind := param[m[2]:m[3]]; kind == "Security" || kind == "Depends" {
		return m
	}
	return nil
}

// Expand statically referenced callables once per route. Skip factories and
// unresolved dependencies rather than treating the injected value as input.
func (d dependencyIndex) expand(r *routeInfo, dirty map[string]bool) bool {
	seen := map[mounts.Node]bool{{File: r.file, Name: r.handler}: true}
	var expanded []string
	changed := false
	var visit func(string, []string)
	visit = func(file string, params []string) {
		for _, param := range params {
			m := dependencyCall(param)
			if m == nil {
				expanded = append(expanded, param)
				continue
			}
			call, _ := readBalanced(param, m[1]-1)
			if len(call) < 2 {
				continue
			}
			args := call[1 : len(call)-1]
			ref := keywordValue(args, "dependency")
			if ref == "" {
				ref, _, _ = cutTopLevel(args, ',')
			}
			ref = strings.TrimSpace(ref)
			if ref == "" {
				if _, decl, ok := strings.Cut(param, ":"); ok {
					ref = annotationType(decl)
				}
			}
			if match := inlineKeyHeader.FindStringIndex(ref); match != nil {
				if key := headerScheme(ref, match[1]-1); key.Name != "" {
					r.keys = append(r.keys, key)
				}
				continue
			}
			node := d.imports[file].Resolve(file, ref, d.byName)
			if seen[node] || node.File == "" {
				continue
			}
			seen[node] = true
			changed = changed || dirty[node.File]
			if key, ok := d.keys[node]; ok {
				r.keys = append(r.keys, key)
			} else {
				visit(node.File, d.params[node])
			}
		}
	}
	visit(r.file, r.params)
	for _, dep := range r.dependencies {
		if dependencyCall(dep) != nil {
			visit(r.file, []string{dep})
		}
	}
	r.params = expanded
	return changed
}
