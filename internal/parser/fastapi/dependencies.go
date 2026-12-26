package fastapi

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/parser/mounts"
	"github.com/tangchengxiang666/DocSync/internal/parser/pymounts"
)

var dependencyDef = regexp.MustCompile(`(?m)^(?:async\s+)?def\s+(\w+)\s*\(`)

type dependencyIndex struct {
	imports map[string]pymounts.Imports
	byName  map[string][]mounts.Node
	params  map[mounts.Node][]string
}

func indexDependencies(sources map[string]string) dependencyIndex {
	d := dependencyIndex{
		imports: map[string]pymounts.Imports{},
		byName:  map[string][]mounts.Node{},
		params:  map[mounts.Node][]string{},
	}
	for file, src := range sources {
		d.imports[file] = pymounts.ParseImports(src)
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

// Expand statically referenced callables once per route. Skip factories and
// unresolved dependencies rather than treating the injected value as input.
func (d dependencyIndex) expand(r *routeInfo, dirty map[string]bool) bool {
	seen := map[mounts.Node]bool{{File: r.file, Name: r.handler}: true}
	var expanded []string
	changed := false
	var visit func(string, []string)
	visit = func(file string, params []string) {
		for _, param := range params {
			m := bindingCall.FindStringSubmatchIndex(param)
			if m == nil || param[m[2]:m[3]] != "Depends" {
				expanded = append(expanded, param)
				continue
			}
			call, _ := readBalanced(param, m[1]-1)
			if len(call) < 3 {
				continue
			}
			args := call[1 : len(call)-1]
			ref := keywordValue(args, "dependency")
			if ref == "" {
				ref, _, _ = cutTopLevel(args, ',')
			}
			node := d.imports[file].Resolve(file, strings.TrimSpace(ref), d.byName)
			if seen[node] || node.File == "" {
				continue
			}
			seen[node] = true
			changed = changed || dirty[node.File]
			visit(node.File, d.params[node])
		}
	}
	visit(r.file, r.params)
	for _, dep := range r.dependencies {
		if m := bindingCall.FindStringSubmatch(dep); m != nil && m[1] == "Depends" {
			visit(r.file, []string{dep})
		}
	}
	r.params = expanded
	return changed
}
