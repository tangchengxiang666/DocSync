package django

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

var skipDirs = map[string]bool{
	".git": true, "__pycache__": true, ".venv": true, "venv": true, "site-packages": true, "node_modules": true,
}

var (
	reRouterReg       = regexp.MustCompile(`router\.register\s*\(\s*r?['"]([^'"]+)['"]\s*,\s*(?:[\w.]+\.)?([A-Za-z_][A-Za-z0-9_]*)`)
	reIncludePath     = regexp.MustCompile(`(?:re_)?path\s*\(\s*r?['"]([^'"]*)['"]\s*,\s*include\s*\(\s*(?:\(\s*)?['"]([^'"]+)['"]`)
	reIncludeRouter   = regexp.MustCompile(`(?:re_)?path\s*\(\s*r?['"]([^'"]*)['"]\s*,\s*include\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)\.urls\s*\)`)
	rePath            = regexp.MustCompile(`\b(?:re_)?path\s*\(\s*r?['"]([^'"]*)['"]\s*,\s*(?:[\w.]+\.)?([A-Za-z_][A-Za-z0-9_]*)(?:\.as_view\s*\(\s*\))?`)
	reAsViewPath      = regexp.MustCompile(`\b(?:re_)?path\s*\(\s*r?['"]([^'"]*)['"]\s*,\s*(?:[\w.]+\.)?([A-Za-z_][A-Za-z0-9_]*)\.as_view`)
	reApiView         = regexp.MustCompile(`@api_view\s*\(\s*\[([^\]]+)\]`)
	reClassView       = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*APIView`)
	reClassVS         = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*(?:ModelViewSet|ViewSet|ReadOnlyModelViewSet)`)
	reDefHTTP         = regexp.MustCompile(`^    def\s+(get|post|put|patch|delete)\s*\(`)
	reDefHTTPInClass  = regexp.MustCompile(`def\s+(get|post|put|patch|delete)\s*\(`)
	reSerializer      = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(\s*serializers\.(?:Serializer|ModelSerializer)`)
	reSerField        = regexp.MustCompile(`^\s+([A-Za-z_][A-Za-z0-9_]*)\s*=\s*serializers\.([A-Za-z_][A-Za-z0-9_]*)\s*\(([^)]*)\)`)
	reSerClass        = regexp.MustCompile(`serializer_class\s*=\s*([A-Za-z_][A-Za-z0-9_]*)`)
	reFuncName        = regexp.MustCompile(`^def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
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
	dset, err := pathnorm.DirtySet(srcDir, changed, ".py")
	if err != nil {
		return nil, err
	}
	if len(dset) == 0 {
		return &ir.Contract{}, nil
	}
	return p.build(files, dset)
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

func filterByDirty(eps []ir.Endpoint, dirty map[string]bool) []ir.Endpoint {
	if dirty == nil {
		return eps
	}
	var out []ir.Endpoint
	for _, ep := range eps {
		if dirty[pathnorm.FileKey(ep.SourceFile)] {
			out = append(out, ep)
		}
	}
	return out
}

func sortedFileKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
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
	for _, f := range files {
		b, _ := os.ReadFile(f)
		contents[f] = string(b)
	}

	serializers := map[string]*ir.Schema{}
	viewHTTP := map[string][]string{}
	viewSerializer := map[string]string{}
	viewReadOnly := map[string]bool{}
	apiViewFuncs := map[string][]string{} // func -> methods
	pathByFunc := map[string]string{}
	pathByView := map[string]string{}
	rawPathByNormalized := map[string]string{}
	funcPathFile := map[string]string{}
	viewPathFile := map[string]string{}
	var routes []ir.Endpoint

	// Pass 0: discover Django include("app.urls") and include(router.urls) route prefixes
	filePrefix := map[string]string{}
	fileRawPrefix := map[string]string{}
	routerPrefixByFile := map[string]string{}
	sortedFiles := sortedFileKeys(contents)
	for pass := 0; pass < 2; pass++ {
		for _, f := range sortedFiles {
			text := contents[f]
			for _, m := range reIncludePath.FindAllStringSubmatch(text, -1) {
				incPrefix := normPath(m[1])
				modPath := m[2]
				if target := resolveDjangoIncludeFile(modPath, sortedFiles); target != "" {
					filePrefix[target] = ir.JoinPaths(filePrefix[f], incPrefix)
					fileRawPrefix[target] = strings.TrimRight(fileRawPrefix[f], "/") + "/" + strings.TrimLeft(m[1], "/")
				}
			}
			for _, m := range reIncludeRouter.FindAllStringSubmatch(text, -1) {
				routerPrefixByFile[f] = ir.JoinPaths(filePrefix[f], normPath(m[1]))
			}
		}
	}

	for _, f := range sortedFiles {
		text := contents[f]
		pfx := filePrefix[f]
		rawPfx := fileRawPrefix[f]
		for _, m := range rePath.FindAllStringSubmatch(text, -1) {
			if m[2] == "include" {
				continue
			}
			full := ir.JoinPaths(pfx, normPath(m[1]))
			rawPathByNormalized[ir.NormalizeHTTPPath(full)] = rawPfx + "/" + m[1]
			pathByFunc[m[2]] = full
			pathByView[m[2]] = full
			funcPathFile[m[2]] = f
			viewPathFile[m[2]] = f
		}
		for _, m := range reAsViewPath.FindAllStringSubmatch(text, -1) {
			full := ir.JoinPaths(pfx, normPath(m[1]))
			rawPathByNormalized[ir.NormalizeHTTPPath(full)] = rawPfx + "/" + m[1]
			pathByView[m[2]] = full
			viewPathFile[m[2]] = f
		}
	}

	for _, f := range sortedFileKeys(contents) {
		text := contents[f]
		lines := strings.Split(text, "\n")
		var pendingAPI []string
		var pendingLine int
		inSer := ""
		inView := ""
		for i, line := range lines {
			ln := i + 1
			trim := strings.TrimSpace(line)
			if m := reSerializer.FindStringSubmatch(trim); m != nil {
				inSer = m[1]
				serializers[inSer] = &ir.Schema{Type: "object", Name: inSer, Properties: map[string]*ir.Schema{}}
			}
			if inSer != "" && strings.HasPrefix(trim, "class ") && !strings.Contains(trim, inSer) {
				inSer = ""
			}
			if fm := reSerField.FindStringSubmatch(line); fm != nil && inSer != "" {
				serializers[inSer].Properties[fm[1]] = fieldSchema(fm[2], fm[3])
			}
			if m := reClassView.FindStringSubmatch(trim); m != nil {
				inView = m[1]
				if _, ok := viewHTTP[inView]; !ok {
					viewHTTP[inView] = nil
				}
			}
			if m := reClassVS.FindStringSubmatch(trim); m != nil {
				inView = m[1]
				viewReadOnly[inView] = strings.Contains(trim, "ReadOnlyModelViewSet")
			}
			if m := reDefHTTP.FindStringSubmatch(trim); m != nil && inView != "" {
				viewHTTP[inView] = append(viewHTTP[inView], strings.ToUpper(m[1]))
			}
			if m := reSerClass.FindStringSubmatch(trim); m != nil && inView != "" {
				viewSerializer[inView] = m[1]
			}
			if m := reApiView.FindStringSubmatch(trim); m != nil {
				pendingAPI = parseHTTPList(m[1])
				pendingLine = ln
			}
			if fn := reFuncName.FindStringSubmatch(trim); fn != nil && pendingAPI != nil {
				apiViewFuncs[fn[1]] = pendingAPI
				pendingAPI = nil
				_ = pendingLine
			}
		}
	}

	type reg struct {
		prefix, view, file string
		line               int
	}
	var regs []reg
	for _, f := range sortedFiles {
		text := contents[f]
		rPfx := routerPrefixByFile[f]
		if rPfx == "" {
			rPfx = filePrefix[f]
		}
		for _, m := range reRouterReg.FindAllStringSubmatch(text, -1) {
			regs = append(regs, reg{
				prefix: ir.JoinPaths(rPfx, normPath(m[1])), view: m[2], file: f,
				line: lineNumberAt(text, m[0]),
			})
		}
	}
	sort.Slice(regs, func(i, j int) bool {
		if regs[i].file != regs[j].file {
			return regs[i].file < regs[j].file
		}
		return regs[i].line < regs[j].line
	})
	for _, r := range regs {
		addViewSet(&routes, r.prefix, r.file, r.line, viewSerializer[r.view], serializers, viewReadOnly[r.view])
	}

	for _, f := range sortedFileKeys(contents) {
		text := contents[f]
		for view, methods := range collectAPIViewMethods(text) {
			p := pathByView[view]
			if p == "" {
				continue
			}
			srcFile := viewPathFile[view]
			if srcFile == "" {
				srcFile = f
			}
			ser := viewSerializer[view]
			for _, method := range methods {
				ep := ir.Endpoint{Method: method, Path: p, SourceFile: srcFile, Line: 1}
				if ser != "" && methodAllowsBody(method) {
					ep.RequestBody = cloneSch(serializers[ser])
				}
				routes = append(routes, ep)
			}
		}
	}
	for fn, methods := range apiViewFuncs {
		p := pathByFunc[fn]
		if p == "" {
			continue
		}
		file := funcPathFile[fn]
		if file == "" {
			file = firstFile(contents, "def "+fn)
		}
		appendRoutesForMethods(&routes, methods, p, file, 1, serializers, "")
	}

	routes = dedupe(filterByDirty(routes, dirty))
	for i := range routes {
		attachDjangoPathParams(&routes[i], rawPathByNormalized[ir.NormalizeHTTPPath(routes[i].Path)])
	}
	return &ir.Contract{Endpoints: routes}, nil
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

func appendRoutesForMethods(routes *[]ir.Endpoint, methods []string, path, file string, line int, serializers map[string]*ir.Schema, serName string) {
	for _, method := range methods {
		ep := ir.Endpoint{Method: method, Path: path, SourceFile: file, Line: line}
		if serName != "" && methodAllowsBody(method) {
			ep.RequestBody = cloneSch(serializers[serName])
		}
		*routes = append(*routes, ep)
	}
}

func addViewSet(routes *[]ir.Endpoint, prefix, file string, line int, serName string, serializers map[string]*ir.Schema, readOnly bool) {
	steps := []struct {
		m string
		s string
	}{
		{"GET", ""}, {"POST", ""}, {"GET", "{pk}"}, {"PUT", "{pk}"}, {"PATCH", "{pk}"}, {"DELETE", "{pk}"},
	}
	if readOnly {
		steps = []struct {
			m string
			s string
		}{
			{"GET", ""}, {"GET", "{pk}"},
		}
	}
	for _, st := range steps {
		p := prefix
		if st.s != "" {
			p = ir.JoinPaths(prefix, st.s)
		}
		ep := ir.Endpoint{Method: st.m, Path: p, SourceFile: file, Line: line}
		if methodAllowsBody(st.m) && serName != "" {
			ep.RequestBody = cloneSch(serializers[serName])
		}
		*routes = append(*routes, ep)
	}
}

func firstFile(contents map[string]string, needle string) string {
	for _, f := range sortedFileKeys(contents) {
		if strings.Contains(contents[f], needle) {
			return f
		}
	}
	return ""
}

func parseHTTPList(raw string) []string {
	var out []string
	for _, m := range reQuotedHTTP.FindAllStringSubmatch(raw, -1) {
		out = append(out, strings.ToUpper(m[1]))
	}
	return out
}

func normPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, "^")
	p = strings.TrimSuffix(p, "$")
	p = strings.TrimSuffix(p, "/?")
	p = strings.Trim(p, "/")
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
	for _, seg := range strings.Split(ep.Path, "/") {
		if len(seg) > 2 && seg[0] == '{' && seg[len(seg)-1] == '}' {
			name := seg[1 : len(seg)-1]
			if name != "" && !seen[name] {
				seen[name] = true
				typ := typeByName[name]
				if typ == "" {
					typ = "string"
				}
				ep.Parameters = append(ep.Parameters, ir.Parameter{
					Name:     name,
					In:       "path",
					Required: true,
					Schema:   &ir.Schema{Type: typ},
				})
			}
		}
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
