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
	dependencyClass     = regexp.MustCompile(`(?m)^class\s+(\w+)(?:\s*\([^\n]*\))?\s*:`)
	constructor         = regexp.MustCompile(`(?m)^[ \t]+def\s+__init__\s*\(`)
	callMethod          = regexp.MustCompile(`(?m)^[ \t]+(?:async\s+)?def\s+__call__\s*\(`)
	instanceDeclaration = regexp.MustCompile(`(?m)^(\w+)(?:\s*:\s*[\w.]+)?\s*=\s*([\w.]+)\s*\(`)
	inlineInstance      = regexp.MustCompile(`^([\w.]+)\s*\(`)
)

type dependencyIndex struct {
	imports   map[string]pymounts.Imports
	byName    map[string][]mounts.Node
	params    map[mounts.Node][]string
	keys      map[mounts.Node]ir.SecurityRequirement
	calls     map[mounts.Node][]string
	instances map[mounts.Node]string
}

func indexDependencies(sources map[string]string) dependencyIndex {
	d := dependencyIndex{
		imports: map[string]pymounts.Imports{},
		byName:  map[string][]mounts.Node{},
		params:  map[mounts.Node][]string{},
		keys:    map[mounts.Node]ir.SecurityRequirement{}, calls: map[mounts.Node][]string{}, instances: map[mounts.Node]string{},
	}
	for file, src := range sources {
		d.imports[file] = pymounts.ParseImports(src)
		for _, m := range dependencyClass.FindAllStringSubmatchIndex(src, -1) {
			body := extractIndentedBlock(src, m[1])
			n := mounts.Node{File: file, Name: src[m[2]:m[3]]}
			d.byName[n.Name] = append(d.byName[n.Name], n)
			if sig := methodArgs(body, constructor); sig != nil {
				d.params[n] = sig
			}
			if sig := methodArgs(body, callMethod); sig != nil {
				d.calls[n] = sig
			}
		}
		for _, m := range instanceDeclaration.FindAllStringSubmatchIndex(src, -1) {
			n := mounts.Node{File: file, Name: src[m[2]:m[3]]}
			ref := src[m[4]:m[5]]
			if key, ok := securityScheme(ref, src[m[1]-1:]); ok {
				d.keys[n] = key
			} else {
				d.instances[n] = ref
			}
			d.byName[n.Name] = append(d.byName[n.Name], n)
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

func methodArgs(body string, pattern *regexp.Regexp) []string {
	m := pattern.FindStringIndex(body)
	if m == nil {
		return nil
	}
	sig, _ := readBalanced(body, m[1]-1)
	if len(sig) < 2 {
		return nil
	}
	params := splitParamsAware(sig[1 : len(sig)-1])
	if len(params) > 0 {
		params = params[1:]
	} // Python supplies self.
	return params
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
func (d dependencyIndex) expand(r *routeInfo, dirty map[string]bool, models map[string]*pyClass) bool {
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
				if _, _, keyword := cutTopLevel(ref, '='); keyword {
					ref = ""
				}
			}
			ref = strings.TrimSpace(ref)
			if ref == "" {
				if _, decl, ok := strings.Cut(param, ":"); ok {
					ref = annotationType(decl)
				}
			}
			useSecurity := func(key ir.SecurityRequirement) {
				if key.Definition.Type == "oauth2" {
					key.Scopes = scopeNames(args)
				}
				r.keys = append(r.keys, key)
			}
			if m := inlineInstance.FindStringSubmatchIndex(ref); m != nil {
				class := ref[m[2]:m[3]]
				if key, ok := securityScheme(class, ref[m[1]-1:]); ok {
					useSecurity(key)
					continue
				}
				node := d.imports[file].Resolve(file, class, d.byName)
				if node.File != "" && !seen[node] {
					seen[node] = true
					changed = changed || dirty[node.File]
					visit(node.File, d.calls[node])
				}
				continue
			}
			node := d.imports[file].Resolve(file, ref, d.byName)
			if node.File == "" {
				continue
			}
			changed = changed || dirty[node.File]
			if key, ok := d.keys[node]; ok {
				useSecurity(key)
				continue
			}
			if seen[node] {
				continue
			}
			seen[node] = true
			if typ, ok := d.instances[node]; ok {
				cls := d.imports[node.File].Resolve(node.File, typ, d.byName)
				if cls.File != "" {
					changed = changed || dirty[cls.File]
					visit(cls.File, d.calls[cls])
				}
			} else if model := models[node.Name]; model != nil && model.file == node.File && d.params[node] == nil {
				// Pydantic synthesizes its constructor from the model's fields.
				r.modelDeps = append(r.modelDeps, node.Name)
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
