package django

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/mounts"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

var skipDirs = map[string]bool{
	".git": true, "__pycache__": true, ".venv": true, "venv": true, "site-packages": true, "node_modules": true,
}

var (
	reRouterReg        = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\.register\s*\(\s*r?['"]([^'"]+)['"]\s*,\s*(?:[\w.]+\.)?([A-Za-z_][A-Za-z0-9_]*)`)
	reIncludePath      = regexp.MustCompile(`(?:re_)?path\s*\(\s*r?['"]([^'"]*)['"]\s*,\s*include\s*\(\s*(?:\(\s*)?['"]([^'"]+)['"]`)
	reIncludeRouter    = regexp.MustCompile(`(?:re_)?path\s*\(\s*r?['"]([^'"]*)['"]\s*,\s*include\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)\.urls\s*\)`)
	rePath             = regexp.MustCompile(`\b(?:re_)?path\s*\(\s*r?['"]([^'"]*)['"]\s*,\s*([\w.]+)`)
	reApiView          = regexp.MustCompile(`@api_view\s*\(\s*\[([^\]]+)\]`)
	reClassView        = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*APIView`)
	reClassVS          = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*(?:ModelViewSet|ViewSet|ReadOnlyModelViewSet)`)
	reDefHTTPInClass   = regexp.MustCompile(`def\s+(get|post|put|patch|delete)\s*\(`)
	reSerializer       = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(\s*serializers\.(?:Serializer|ModelSerializer)`)
	reSerField         = regexp.MustCompile(`^\s+([A-Za-z_][A-Za-z0-9_]*)\s*=\s*serializers\.([A-Za-z_][A-Za-z0-9_]*)\s*\(([^)]*)\)`)
	reSerClass         = regexp.MustCompile(`serializer_class\s*=\s*([A-Za-z_][A-Za-z0-9_]*)`)
	reFuncName         = regexp.MustCompile(`^def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	reQuotedHTTP       = regexp.MustCompile(`['"](GET|POST|PUT|PATCH|DELETE)['"]`)
	reDjangoParam      = regexp.MustCompile(`<(?:([a-z_]+):)?([^>]+)>`)
	reDjangoNamedGroup = regexp.MustCompile(`\(\?P<([A-Za-z_][A-Za-z0-9_]*)>([^)]*)\)`)
)

type Parser struct{}

func New() *Parser { return &Parser{} }

func (p *Parser) Name() string { return "django" }

func (p *Parser) Parse(srcDir string) (*ir.Contract, error) {
	files, err := collectPy(srcDir)
	if err != nil {
		return nil, err
	}
	return p.build(files, nil)
}

func (p *Parser) ParseChanged(srcDir string, changed []string) (*ir.Contract, error) {
	files, err := collectPy(srcDir)
	if err != nil {
		return nil, err
	}
	changedFiles := pathnorm.MatchChangedFiles(srcDir, files, changed)
	if len(changedFiles) == 0 {
		return &ir.Contract{}, nil
	}
	return p.build(files, changedFiles)
}

func collectPy(srcDir string) ([]string, error) {
	var files []string
	err := filepath.Walk(srcDir, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() {
			if path != srcDir && skipDirs[fi.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(fi.Name()), ".py") {
			files = append(files, filepath.Clean(path))
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func lineNumberAt(text, substr string) int {
	idx := strings.Index(text, substr)
	if idx < 0 {
		return 1
	}
	return 1 + strings.Count(text[:idx], "\n")
}

func methodAllowsBody(method string) bool {
	switch strings.ToUpper(method) {
	case "POST", "PUT", "PATCH":
		return true
	default:
		return false
	}
}

func (p *Parser) build(files []string, dirty map[string]bool) (*ir.Contract, error) {
	contents := map[string]string{}
	graph := mounts.Graph{}
	serializers := map[string]*ir.Schema{}
	viewHTTP := map[string][]string{}
	viewSerializer := map[string]string{}
	viewReadOnly := map[string]bool{}
	changedViews := map[string]bool{}
	changedSerializers := map[string]bool{}

	// Collect declarations and raw mount paths first. Keeping converters until
	// the complete path is known preserves types from every include and router.
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		text := string(b)
		contents[f] = text
		for _, m := range reIncludePath.FindAllStringSubmatch(text, -1) {
			if target := resolveDjangoIncludeFile(m[2], files); target != "" {
				graph.Add(mounts.Node{File: f}, mounts.Node{File: target}, stripAnchors(m[1]))
			}
		}
		for view, methods := range collectAPIViewMethods(text) {
			viewHTTP[view] = methods
		}
		var pendingAPI []string
		var inSer, inView string
		for _, line := range strings.Split(text, "\n") {
			trim := strings.TrimSpace(line)
			if strings.HasPrefix(trim, "class ") {
				inSer, inView = "", ""
			}
			if m := reSerializer.FindStringSubmatch(trim); m != nil {
				inSer = m[1]
				serializers[inSer] = &ir.Schema{Type: "object", Name: inSer, Properties: map[string]*ir.Schema{}}
				changedSerializers[inSer] = dirty[f]
			}
			if fm := reSerField.FindStringSubmatch(line); fm != nil && inSer != "" {
				serializers[inSer].Properties[fm[1]] = fieldSchema(fm[2], fm[3])
			}
			if m := reClassView.FindStringSubmatch(trim); m != nil {
				inView = m[1]
				changedViews[inView] = dirty[f]
			}
			if m := reClassVS.FindStringSubmatch(trim); m != nil {
				inView = m[1]
				changedViews[inView] = dirty[f]
				viewReadOnly[inView] = strings.Contains(trim, "ReadOnlyModelViewSet")
			}
			if m := reSerClass.FindStringSubmatch(trim); m != nil && inView != "" {
				viewSerializer[inView] = m[1]
			}
			if m := reApiView.FindStringSubmatch(trim); m != nil {
				pendingAPI = parseHTTPList(m[1])
			}
			if fn := reFuncName.FindStringSubmatch(trim); fn != nil && pendingAPI != nil {
				viewHTTP[fn[1]] = pendingAPI
				changedViews[fn[1]] = dirty[f]
				pendingAPI = nil
			}
		}
	}

	var routes []ir.Endpoint
	for _, f := range files {
		text := contents[f]
		root := mounts.Node{File: f}
		prefixes := graph.Prefixes(root, dirty)
		forView := func(view string) []string {
			if changedViews[view] || changedSerializers[viewSerializer[view]] {
				return graph.Prefixes(root, nil)
			}
			return prefixes
		}
		for _, m := range rePath.FindAllStringSubmatch(text, -1) {
			view := strings.TrimSuffix(m[2], ".as_view")
			view = view[strings.LastIndexByte(view, '.')+1:]
			if view == "include" || len(viewHTTP[view]) == 0 {
				continue
			}
			for _, prefix := range forView(view) {
				raw := ir.JoinPaths(prefix, stripAnchors(m[1]))
				for _, method := range viewHTTP[view] {
					ep := ir.Endpoint{Method: method, Path: normPath(raw), SourceFile: f, Line: lineNumberAt(text, m[0])}
					ep.MethodName = view
					if strings.HasSuffix(m[2], ".as_view") {
						ep.Controller, ep.MethodName = view, strings.ToLower(method)
					}
					if methodAllowsBody(method) {
						ep.RequestBody = cloneSch(serializers[viewSerializer[view]])
					}
					attachDjangoPathParams(&ep, raw)
					routes = append(routes, ep)
				}
			}
		}

		routerPaths := map[string][]string{}
		for _, m := range reIncludeRouter.FindAllStringSubmatch(text, -1) {
			routerPaths[m[2]] = append(routerPaths[m[2]], stripAnchors(m[1]))
		}
		for _, m := range reRouterReg.FindAllStringSubmatch(text, -1) {
			router, view := m[1], m[3]
			paths := routerPaths[router]
			if len(paths) == 0 {
				if router != "router" {
					continue
				}
				paths = []string{""} // urlpatterns += router.urls
			}
			for _, prefix := range forView(view) {
				for _, path := range paths {
					raw := ir.JoinPaths(ir.JoinPaths(prefix, path), stripAnchors(m[2]))
					addViewSet(&routes, raw, f, lineNumberAt(text, m[0]), view, viewSerializer[view], serializers, viewReadOnly[view])
				}
			}
		}
	}
	return &ir.Contract{Endpoints: dedupe(routes)}, nil
}

func collectAPIViewMethods(text string) map[string][]string {
	out := map[string][]string{}
	lines := strings.Split(text, "\n")
	inView := ""
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if m := reClassView.FindStringSubmatch(trim); m != nil {
			inView = m[1]
			continue
		}
		if inView != "" && strings.HasPrefix(trim, "class ") {
			inView = ""
			continue
		}
		if m := reDefHTTPInClass.FindStringSubmatch(trim); m != nil && inView != "" {
			out[inView] = append(out[inView], strings.ToUpper(m[1]))
		}
	}
	return out
}

func addViewSet(routes *[]ir.Endpoint, prefix, file string, line int, view, serName string, serializers map[string]*ir.Schema, readOnly bool) {
	steps := []struct{ method, suffix, action string }{
		{"GET", "", "list"}, {"GET", "{pk}", "retrieve"},
		{"POST", "", "create"}, {"PUT", "{pk}", "update"},
		{"PATCH", "{pk}", "partial_update"}, {"DELETE", "{pk}", "destroy"},
	}
	base := normPath(prefix)
	for _, st := range steps {
		if readOnly && st.method != "GET" {
			continue
		}
		ep := ir.Endpoint{Method: st.method, Path: ir.JoinPaths(base, st.suffix), SourceFile: file, Line: line,
			Controller: view, MethodName: st.action}
		if methodAllowsBody(st.method) && serName != "" {
			ep.RequestBody = cloneSch(serializers[serName])
		}
		attachDjangoPathParams(&ep, prefix)
		*routes = append(*routes, ep)
	}
}

func parseHTTPList(raw string) []string {
	var out []string
	for _, m := range reQuotedHTTP.FindAllStringSubmatch(raw, -1) {
		out = append(out, strings.ToUpper(m[1]))
	}
	return out
}

func stripAnchors(p string) string {
	p = strings.TrimPrefix(strings.TrimSpace(p), "^")
	p = strings.TrimSuffix(p, "$")
	return strings.TrimSuffix(p, "/?")
}

func normPath(p string) string {
	p = strings.Trim(stripAnchors(p), "/")
	if p == "" {
		return "/"
	}
	p = reDjangoNamedGroup.ReplaceAllString(p, "{$1}")
	p = reDjangoParam.ReplaceAllString(p, "{$2}")
	return "/" + p
}

func attachDjangoPathParams(ep *ir.Endpoint, rawPath string) {
	typeByName := map[string]string{}
	if rawPath != "" {
		for _, m := range reDjangoParam.FindAllStringSubmatch(rawPath, -1) {
			conv := strings.ToLower(strings.TrimSpace(m[1]))
			name := strings.TrimSpace(m[2])
			if name == "" {
				continue
			}
			switch conv {
			case "int":
				typeByName[name] = "integer"
			default:
				typeByName[name] = "string"
			}
		}
		for _, m := range reDjangoNamedGroup.FindAllStringSubmatch(rawPath, -1) {
			name := strings.TrimSpace(m[1])
			pat := strings.TrimSpace(m[2])
			if name == "" {
				continue
			}
			if isDjangoIntRegex(pat) {
				typeByName[name] = "integer"
			} else if _, exists := typeByName[name]; !exists {
				typeByName[name] = "string"
			}
		}
	}
	seen := map[string]bool{}
	for _, p := range ep.Parameters {
		if p.In == "path" {
			seen[p.Name] = true
		}
	}
	for _, name := range ir.PathParamNames(ep.Path) {
		if seen[name] {
			continue
		}
		seen[name] = true
		typ := typeByName[name]
		if typ == "" {
			typ = "string"
		}
		ep.Parameters = append(ep.Parameters, ir.Parameter{
			Name: name, In: "path", Required: true, Schema: &ir.Schema{Type: typ},
		})
	}
}

func fieldSchema(kind, args string) *ir.Schema {
	s := &ir.Schema{Required: strings.Contains(args, "required=True")}
	switch {
	case strings.Contains(kind, "Integer"):
		s.Type = "integer"
	case strings.Contains(kind, "Boolean"):
		s.Type = "boolean"
	case strings.Contains(kind, "Decimal"), strings.Contains(kind, "Float"):
		s.Type = "number"
	default:
		s.Type = "string"
	}
	if strings.Contains(args, "allow_null=True") {
		s.Nullable = true
	}
	return s
}

func cloneSch(s *ir.Schema) *ir.Schema {
	if s == nil {
		return nil
	}
	cp := *s
	if len(s.Properties) > 0 {
		cp.Properties = map[string]*ir.Schema{}
		for k, v := range s.Properties {
			if v == nil {
				continue
			}
			c := *v
			cp.Properties[k] = &c
		}
	}
	return &cp
}

func dedupe(eps []ir.Endpoint) []ir.Endpoint {
	seen := map[string]bool{}
	var out []ir.Endpoint
	for _, ep := range eps {
		k := strings.ToUpper(ep.Method) + " " + ir.NormalizeHTTPPath(ep.Path)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, ep)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Method < out[j].Method
	})
	return out
}

func isDjangoIntRegex(pat string) bool {
	pat = strings.TrimSpace(pat)
	return pat == `\d+` || pat == `[0-9]+` || strings.HasPrefix(pat, `\d{`) || strings.HasPrefix(pat, `[0-9]{`)
}

func resolveDjangoIncludeFile(modPath string, files []string) string {
	modPath = strings.TrimSpace(modPath)
	if modPath == "" {
		return ""
	}
	rel := strings.ReplaceAll(modPath, ".", "/")
	suffixes := []string{
		"/" + rel + ".py",
		"/" + rel + "/__init__.py",
	}
	exact := []string{
		rel + ".py",
		rel + "/__init__.py",
	}
	for _, f := range files {
		norm := filepath.ToSlash(f)
		for _, ex := range exact {
			if norm == ex {
				return f
			}
		}
		for _, suf := range suffixes {
			if strings.HasSuffix(norm, suf) {
				return f
			}
		}
	}
	return ""
}
