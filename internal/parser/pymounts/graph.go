// Package pymounts resolves literal Python router declarations and registrations.
package pymounts

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/mounts"
)

type syntax struct {
	declaration, registration, prefix *regexp.Regexp
	override                          bool
}

var (
	fastAPI = syntax{
		regexp.MustCompile(`(?m)^[ \t]*(\w+)\s*=\s*(?:\w+\.)?APIRouter\s*\(([^)]*)\)`),
		regexp.MustCompile(`(?m)^[ \t]*([\w.]+)\.include_router\s*\(\s*(?:router\s*=\s*)?([\w.]+)\s*(,[^)]*)?\)`),
		regexp.MustCompile(`(?:^|,)\s*prefix\s*=\s*['"]([^'"]*)['"]`), false,
	}
	flask = syntax{
		regexp.MustCompile(`(?m)^[ \t]*(\w+)\s*=\s*(?:\w+\.)?Blueprint\s*\(([^)]*)\)`),
		regexp.MustCompile(`(?m)^[ \t]*([\w.]+)\.register_blueprint\s*\(\s*(?:blueprint\s*=\s*)?([\w.]+)\s*(,[^)]*)?\)`),
		regexp.MustCompile(`(?:^|,)\s*url_prefix\s*=\s*['"]([^'"]*)['"]`), true,
	}
	importLine = regexp.MustCompile(`(?m)^[ \t]*(?:from[ \t]+([\w.]+)[ \t]+)?import[ \t]+(\([^)]*\)|[^#\r\n;]+)`)
)

func FastAPI(files []string, sources map[string]string) mounts.Graph {
	return fastAPI.build(files, sources)
}

func Flask(files []string, sources map[string]string) mounts.Graph {
	return flask.build(files, sources)
}

func (s syntax) build(files []string, sources map[string]string) mounts.Graph {
	graph := mounts.Graph{}
	defaults := map[mounts.Node]string{}
	byName := map[string][]mounts.Node{}
	for _, file := range files {
		for _, m := range s.declaration.FindAllStringSubmatch(sources[file], -1) {
			n := mounts.Node{File: file, Name: m[1]}
			if _, ok := defaults[n]; !ok {
				byName[n.Name] = append(byName[n.Name], n)
			}
			defaults[n] = ""
			if p := s.prefix.FindStringSubmatch(m[2]); p != nil {
				defaults[n] = p[1]
			}
		}
	}
	for _, file := range files {
		registrations := s.registration.FindAllStringSubmatch(sources[file], -1)
		if len(registrations) == 0 {
			continue
		}
		imports := ParseImports(sources[file])
		resolve := func(ref string) mounts.Node { return imports.Resolve(file, ref, byName) }
		for _, m := range registrations {
			child := resolve(m[2])
			if child.File == "" {
				continue
			}
			parent := resolve(m[1])
			if parent.File == "" {
				parent = mounts.Node{File: file, Name: m[1]}
			}
			// Keep the registration file in the ancestry for incremental scans.
			if parent.File != file {
				local := mounts.Node{File: file, Name: "@" + m[1]}
				graph.Add(parent, local, "")
				parent = local
			}
			prefix := defaults[child]
			if p := s.prefix.FindStringSubmatch(m[3]); p != nil {
				if s.override {
					prefix = p[1]
				} else {
					prefix = ir.JoinPaths(p[1], prefix)
				}
			}
			graph.Add(parent, child, prefix)
		}
	}
	// Standalone routers still expose their own declared prefix.
	for n, prefix := range defaults {
		if prefix != "" && len(graph[n]) == 0 {
			graph.Add(mounts.Node{File: n.File}, n, prefix)
		}
	}
	return graph
}

// Imports maps local Python identifiers to their imported names.
type Imports map[string]string

func ParseImports(src string) Imports {
	out := Imports{}
	for _, m := range importLine.FindAllStringSubmatch(src, -1) {
		module := m[1]
		if module != "" && !strings.HasSuffix(module, ".") {
			module += "."
		}
		for _, part := range strings.Split(strings.Trim(m[2], "() \t"), ",") {
			fields := strings.Fields(part)
			if len(fields) == 0 {
				continue
			}
			name := fields[0]
			if len(fields) == 3 && fields[1] == "as" {
				name = fields[2]
			} else if module == "" {
				// Plain "import package.module" already uses its full name.
				continue
			}
			out[name] = module + fields[0]
		}
	}
	return out
}

// Expand substitutes the module or alias at the start of a dotted reference.
func (imports Imports) Expand(ref string) string {
	head, rest, dotted := strings.Cut(ref, ".")
	if target, ok := imports[head]; ok {
		ref = target
		if dotted {
			ref += "." + rest
		}
	}
	return ref
}

// Resolve keeps declarations scoped to their module, including relative imports.
func (imports Imports) Resolve(file, ref string, byName map[string][]mounts.Node) mounts.Node {
	ref = imports.Expand(ref)
	i := strings.LastIndexByte(ref, '.')
	if i < 0 {
		return mounts.Node{File: file, Name: ref}
	}
	module, name := ref[:i], ref[i+1:]
	if strings.Trim(module, ".") == "" {
		module += "."
	}
	return resolveModule(file, module, byName[name])
}

// Resolve relative imports from the importing package. Absolute imports can
// use any source root, but ambiguous suffixes must never cross-wire routers.
func resolveModule(file, module string, candidates []mounts.Node) mounts.Node {
	tail := strings.TrimLeft(module, ".")
	dots := len(module) - len(tail)
	want := strings.ReplaceAll(tail, ".", "/")
	if dots > 0 {
		dir := filepath.Dir(file)
		for i := 1; i < dots; i++ {
			dir = filepath.Dir(dir)
		}
		want = filepath.ToSlash(filepath.Join(dir, want))
	}
	var match mounts.Node
	for _, n := range candidates {
		path := strings.TrimSuffix(filepath.ToSlash(n.File), ".py")
		path = strings.TrimSuffix(path, "/__init__")
		if path != want && (dots > 0 || !strings.HasSuffix(path, "/"+want)) {
			continue
		}
		if match.File != "" {
			return mounts.Node{}
		}
		match = n
	}
	return match
}
