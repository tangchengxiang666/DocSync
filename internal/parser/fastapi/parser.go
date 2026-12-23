package fastapi

import (
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/affected"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

const maxDepth = 64

// Parser statically analyzes FastAPI Python sources.
type Parser struct{}

func New() *Parser { return &Parser{} }

type pyField struct {
	name     string
	alias    string
	typ      string
	required bool
}

type pyClass struct {
	name   string
	bases  []string
	fields []pyField
	file   string
}

type routerInfo struct {
	name   string
	prefix string
}

type routeInfo struct {
	handler       string
	method        string
	path          string
	routerVar     string
	responseModel string
	file          string
	line          int
	params        []string
	funcLine      int
}

func (p *Parser) Parse(srcDir string) (*ir.Contract, error) {
	idx, routers, prefixes, routes, err := p.scanDir(srcDir)
	if err != nil {
		return nil, err
	}
	return &ir.Contract{Endpoints: buildEndpoints(idx, routers, prefixes, routes)}, nil
}

func (p *Parser) ParseChanged(srcDir string, changedFiles []string) (*ir.Contract, error) {
	dset, err := pathnorm.DirtySet(srcDir, changedFiles, ".py")
	if err != nil {
		return nil, err
	}
	if len(dset) == 0 {
		return &ir.Contract{}, nil
	}
	idx, routers, prefixes, routes, err := p.scanDir(srcDir)
	if err != nil {
		return nil, err
	}
	var picked []routeInfo
	for _, r := range routes {
		if dset[pathnorm.FileKey(r.file)] || routeUsesDirtyModels(r, idx, dset) {
			picked = append(picked, r)
		}
	}
	return &ir.Contract{Endpoints: buildEndpoints(idx, routers, prefixes, picked)}, nil
}

func (p *Parser) scanDir(srcDir string) (map[string]*pyClass, map[string]routerInfo, map[string]string, []routeInfo, error) {
	srcDir, err := pathnorm.AbsNorm(srcDir)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	files, err := collectPyFiles(srcDir)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	idx, routers, prefixes, routes := twoPhaseScan(files)
	return idx, routers, prefixes, routes, nil
}

func skipPyDir(name string) bool {
	switch name {
	case ".git", "__pycache__", ".venv", "venv", "site-packages":
		return true
	}
	return false
}

var classRe = regexp.MustCompile(`(?m)^class\s+(\w+)\s*\(([^)]*)\)\s*:`)

func parseClasses(src, file string, idx map[string]*pyClass) {
	for _, m := range classRe.FindAllStringSubmatchIndex(src, -1) {
		name := src[m[2]:m[3]]
		basesRaw := src[m[4]:m[5]]
		pc := &pyClass{name: name, file: file}
		for _, b := range strings.Split(basesRaw, ",") {
			b = strings.TrimSpace(strings.Split(b, "[")[0])
			if b != "" {
				pc.bases = append(pc.bases, b)
			}
		}
		if !isModel(pc.bases) {
			continue
		}
		bodyStart := m[1]
		body := extractIndentedBlock(src, bodyStart)
		pc.fields = parseFields(body)
		idx[name] = pc
	}
}

func isModel(bases []string) bool {
	for _, b := range bases {
		if b == "BaseModel" || strings.Contains(b, "BaseModel") {
			return true
		}
	}
	return false
}

func parseFields(body string) []pyField {
	var fields []pyField
	for body != "" {
		line, restOfBody, _ := strings.Cut(body, "\n")
		body = restOfBody
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		name := strings.TrimSpace(parts[0])
		typ, rhs, assigned := strings.Cut(parts[1], "=")
		rhs = strings.TrimSpace(rhs)
		pf := pyField{name: name, typ: strings.TrimSpace(strings.SplitN(typ, "#", 2)[0]), required: !assigned || rhs == "..."}
		if loc := fieldCall.FindStringIndex(rhs); loc != nil {
			open := loc[1] - 1
			args, _ := readBalanced(rhs, open)
			if !strings.HasSuffix(args, ")") && body != "" {
				joined := rhs + "\n" + body
				if multi, end := readBalanced(joined, open); strings.HasSuffix(multi, ")") {
					args = multi
					_, body, _ = strings.Cut(joined[end:], "\n")
				}
			}
			if len(args) >= 2 && strings.HasSuffix(args, ")") {
				pf.required = isPydanticFieldRequired(args[1 : len(args)-1])
				pf.alias = extractKw(args, "alias")
			}
		}
		fields = append(fields, pf)
	}
	return fields
}

func parseRouters(src string, routers map[string]routerInfo) {
	re := regexp.MustCompile(`(\w+)\s*=\s*APIRouter\s*\(\s*prefix\s*=\s*['"]([^'"]+)['"]`)
	for _, m := range re.FindAllStringSubmatch(src, -1) {
		routers[m[1]] = routerInfo{name: m[1], prefix: m[2]}
	}
}

func parseIncludes(src string, appPrefix map[string]string, routers map[string]routerInfo) {
	re := regexp.MustCompile(`(\w+)\.include_router\s*\(\s*(\w+)\s*(?:,\s*prefix\s*=\s*['"]([^'"]+)['"])?`)
	for _, m := range re.FindAllStringSubmatch(src, -1) {
		host := m[1]
		rvar := m[2]
		extra := ""
		if len(m) > 3 {
			extra = m[3]
		}
		base := appPrefix[host]
		rp := routers[rvar].prefix
		appPrefix[rvar] = ir.JoinPaths(ir.JoinPaths(base, extra), rp)
	}
}

var routeDeco = regexp.MustCompile(`@(\w+)\.(get|post|put|delete|patch)\s*\(\s*['"]([^'"]+)['"]`)

func parseRoutes(src, file string) []routeInfo {
	var out []routeInfo
	lines := strings.Split(src, "\n")
	for i, line := range lines {
		m := routeDeco.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		r := routeInfo{
			method:    strings.ToUpper(m[2]),
			path:      m[3],
			routerVar: m[1],
			file:      file,
			line:      i + 1,
		}
		if j := strings.Index(line, "response_model="); j >= 0 {
			r.responseModel = strings.Trim(strings.Split(strings.Split(line[j:], "=")[1], ",")[0], " )")
		}
		for k := i + 1; k < len(lines) && k < i+5; k++ {
			if strings.Contains(lines[k], "def ") || strings.Contains(lines[k], "async def ") {
				r.funcLine = k + 1
				before, _, _ := strings.Cut(lines[k], "(")
				_, r.handler, _ = strings.Cut(before, "def ")
				r.handler = strings.TrimSpace(r.handler)
				r.params = parseFuncParams(lines[k])
				break
			}
		}
		out = append(out, r)
	}
	return out
}

func parseFuncParams(line string) []string {
	i := strings.Index(line, "(")
	j := strings.LastIndex(line, ")")
	if i < 0 || j < 0 || j <= i {
		return nil
	}
	var params []string
	for _, p := range strings.Split(line[i+1:j], ",") {
		p = strings.TrimSpace(p)
		if p == "" || strings.HasPrefix(p, "*") {
			continue
		}
		params = append(params, p)
	}
	return params
}

func buildEndpoints(idx map[string]*pyClass, routers map[string]routerInfo, prefixes map[string]string, routes []routeInfo) []ir.Endpoint {
	if prefixes == nil {
		prefixes = map[string]string{"app": ""}
	}
	for name, ri := range routers {
		if prefixes[name] == "" {
			prefixes[name] = ri.prefix
		}
	}
	var eps []ir.Endpoint
	seen := map[string]bool{}
	for _, r := range routes {
		full := ir.JoinPaths(prefixes[r.routerVar], r.path)
		key := r.method + " " + full
		if seen[key] {
			continue
		}
		seen[key] = true
		ep := ir.Endpoint{
			Method:     r.method,
			Path:       ir.NormalizeHTTPPath(full),
			SourceFile: r.file,
			MethodName: r.handler,
			Line:       r.line,
			Responses:  map[string]*ir.Schema{"200": {Type: "object"}},
		}
		if r.responseModel != "" {
			if sch := modelSchema(idx, strings.TrimSpace(r.responseModel), map[string]bool{}, 0); sch != nil {
				ep.Responses["200"] = sch
			}
		}
		for _, ps := range r.params {
			addParamFromSig(idx, ps, full, &ep)
		}
		eps = append(eps, ep)
	}
	sort.Slice(eps, func(i, j int) bool {
		if eps[i].Path != eps[j].Path {
			return eps[i].Path < eps[j].Path
		}
		return eps[i].Method < eps[j].Method
	})
	return eps
}

func addParamFromSig(idx map[string]*pyClass, sig, routePath string, ep *ir.Endpoint) {
	if strings.Contains(sig, "Depends(") {
		return
	}
	name := sig
	typ := ""
	if parts := strings.SplitN(sig, ":", 2); len(parts) == 2 {
		name = strings.TrimSpace(parts[0])
		typ = strings.TrimSpace(strings.Split(parts[1], "=")[0])
	}
	if alias := extractKw(sig, "alias"); alias != "" {
		name = alias
	}
	for _, skip := range []string{"Request", "Response", "BackgroundTasks", "WebSocket", "Session"} {
		if strings.Contains(typ, skip) {
			return
		}
	}
	paramSchema := func(t string) *ir.Schema {
		if sch := modelSchema(idx, t, map[string]bool{}, 0); sch != nil {
			return sch
		}
		return primitive(t)
	}
	if strings.Contains(sig, "Header(") {
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "header", Schema: paramSchema(typ)})
		return
	}
	if strings.Contains(sig, "Path(") {
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "path", Required: true, Schema: paramSchema(typ)})
		return
	}
	if strings.Contains(sig, "Query(") {
		req := !strings.Contains(sig, "=") && !strings.Contains(typ, "Optional") && !strings.Contains(typ, "| None")
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "query", Required: req, Schema: paramSchema(typ)})
		return
	}
	if strings.Contains(sig, "Body(") {
		if sch := modelSchema(idx, typ, map[string]bool{}, 0); sch != nil {
			ep.RequestBody = sch
		}
		return
	}
	if isPydanticModel(idx, typ) {
		if sch := modelSchema(idx, typ, map[string]bool{}, 0); sch != nil {
			ep.RequestBody = sch
		}
		return
	}
	if strings.Contains(routePath, "{"+name+"}") {
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "path", Required: true, Schema: paramSchema(typ)})
		return
	}
	req := !strings.Contains(sig, "=") && !strings.Contains(typ, "Optional")
	ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "query", Required: req, Schema: paramSchema(typ)})
}

func modelSchema(idx map[string]*pyClass, name string, visited map[string]bool, depth int) *ir.Schema {
	if depth > maxDepth || name == "" {
		return nil
	}
	name = strings.TrimSpace(name)
	if inner, ok := unwrapListType(name); ok {
		item := modelSchema(idx, inner, visited, depth+1)
		if item == nil {
			item = primitive(inner)
		}
		return &ir.Schema{Type: "array", Items: item}
	}
	if strings.Contains(name, "|") {
		parts := splitTypeUnion(name)
		var chosen string
		nullable := false
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "None" {
				nullable = true
				continue
			}
			if chosen == "" {
				chosen = p
			}
		}
		if chosen == "" {
			return nil
		}
		s := modelSchema(idx, chosen, visited, depth+1)
		if s == nil {
			s = primitive(chosen)
		}
		if nullable {
			s.Nullable = true
		}
		return s
	}
	if strings.HasPrefix(name, "Optional[") {
		inner := strings.TrimSuffix(strings.TrimPrefix(name, "Optional["), "]")
		s := modelSchema(idx, inner, visited, depth+1)
		if s == nil {
			s = primitive(inner)
		}
		s.Nullable = true
		return s
	}
	canon := baseModelName(name)
	pc := idx[canon]
	if pc == nil {
		return nil
	}
	if visited[canon] {
		return &ir.Schema{Type: "object"}
	}
	visited[canon] = true
	defer delete(visited, canon)
	sch := &ir.Schema{Name: pc.name, Type: "object", Properties: map[string]*ir.Schema{}}
	for _, b := range pc.bases {
		if p := idx[b]; p != nil {
			mergeProps(sch, modelSchema(idx, b, visited, depth+1))
		}
	}
	for _, f := range pc.fields {
		key := f.name
		if f.alias != "" {
			key = f.alias
		}
		prop := modelSchema(idx, f.typ, visited, depth+1)
		if prop == nil {
			prop = primitive(f.typ)
		}
		// Pydantic v2 treats nullability and the presence of a default independently.
		prop.Required = f.required
		sch.Properties[key] = prop
	}
	return sch
}

func unwrapListType(name string) (string, bool) {
	for _, p := range []string{"list[", "List["} {
		if strings.HasPrefix(name, p) && strings.HasSuffix(name, "]") {
			inner := name[len(p) : len(name)-1]
			if balancedBrackets(inner) {
				return inner, true
			}
		}
	}
	return "", false
}

func balancedBrackets(s string) bool {
	depth := 0
	for _, ch := range s {
		switch ch {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

func splitTypeUnion(name string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(name); i++ {
		switch name[i] {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case '|':
			if depth == 0 {
				parts = append(parts, name[start:i])
				start = i + 1
			}
		}
	}
	if start < len(name) {
		parts = append(parts, name[start:])
	}
	return parts
}

func mergeProps(dst *ir.Schema, src *ir.Schema) {
	if dst.Properties == nil {
		dst.Properties = map[string]*ir.Schema{}
	}
	if src == nil || src.Properties == nil {
		return
	}
	for k, v := range src.Properties {
		dst.Properties[k] = v
	}
}

func primitive(t string) *ir.Schema {
	t = strings.ToLower(strings.TrimSpace(t))
	switch {
	case strings.Contains(t, "str"):
		return &ir.Schema{Type: "string"}
	case strings.Contains(t, "int"):
		return &ir.Schema{Type: "integer"}
	case strings.Contains(t, "float"):
		return &ir.Schema{Type: "number"}
	case strings.Contains(t, "bool"):
		return &ir.Schema{Type: "boolean"}
	default:
		return &ir.Schema{Type: "string"}
	}
}

func extractIndentedBlock(src string, start int) string {
	rest := src[start:]
	lines := strings.Split(rest, "\n")
	if len(lines) <= 1 {
		return ""
	}
	startLine := 1
	for startLine < len(lines) && strings.TrimSpace(lines[startLine]) == "" {
		startLine++
	}
	if startLine >= len(lines) {
		return ""
	}
	base := indentOf(lines[startLine])
	var b strings.Builder
	for i := startLine; i < len(lines); i++ {
		if lines[i] == "" {
			b.WriteString("\n")
			continue
		}
		if indentOf(lines[i]) < base && strings.TrimSpace(lines[i]) != "" {
			break
		}
		b.WriteString(lines[i])
		b.WriteString("\n")
	}
	return b.String()
}

func indentOf(line string) int {
	n := 0
	for _, ch := range line {
		if ch == ' ' {
			n++
		} else if ch == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func extractKw(line, key string) string {
	i := strings.Index(line, key+"=")
	if i < 0 {
		return ""
	}
	rest := line[i+len(key)+1:]
	for _, q := range []byte{'"', '\''} {
		if len(rest) > 0 && rest[0] == q {
			if j := strings.IndexByte(rest[1:], q); j >= 0 {
				return rest[1 : j+1]
			}
		}
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func isPydanticModel(idx map[string]*pyClass, typ string) bool {
	_, ok := idx[baseModelName(typ)]
	return ok
}

func baseModelName(t string) string {
	t = strings.TrimSpace(strings.Split(t, "=")[0])
	for {
		switch {
		case strings.HasPrefix(t, "Optional["):
			t = strings.TrimSuffix(strings.TrimPrefix(t, "Optional["), "]")
		case strings.HasPrefix(t, "list[") || strings.HasPrefix(t, "List["):
			i := strings.Index(t, "[")
			t = strings.TrimSuffix(t[i+1:], "]")
		case strings.Contains(t, "|"):
			t = strings.TrimSpace(strings.Split(t, "|")[0])
		default:
			return t
		}
	}
}

func routeUsesDirtyModels(r routeInfo, idx map[string]*pyClass, dset map[string]bool) bool {
	forward := map[string][]string{}
	for name, pc := range idx {
		for _, b := range pc.bases {
			if b != "" && b != "BaseModel" {
				forward[name] = append(forward[name], b)
			}
		}
		for _, f := range pc.fields {
			forward[name] = append(forward[name], baseModelName(f.typ))
		}
	}
	seeds := map[string]bool{}
	for n, pc := range idx {
		if dset[pathnorm.FileKey(pc.file)] {
			seeds[n] = true
		}
	}
	affectedNames := affected.Propagate(seeds, affected.Reverse(forward))
	names := []string{}
	if r.responseModel != "" {
		names = append(names, baseModelName(r.responseModel))
	}
	for _, ps := range r.params {
		if parts := strings.SplitN(ps, ":", 2); len(parts) == 2 {
			names = append(names, baseModelName(parts[1]))
		}
	}
	for _, n := range names {
		if affectedNames[n] {
			return true
		}
	}
	return false
}

var fieldCall = regexp.MustCompile(`^(?:pydantic\.)?Field\s*\(`)

func isPydanticFieldRequired(args string) bool {
	for i, arg := range splitParamsAware(args) {
		key, value, keyword := strings.Cut(arg, "=")
		switch strings.TrimSpace(key) {
		case "default_factory":
			if keyword && strings.TrimSpace(value) != "None" {
				return false
			}
		case "default":
			if keyword && strings.TrimSpace(value) != "..." {
				return false
			}
		default:
			if i == 0 && arg != "..." && (!keyword || !validKeyword.MatchString(strings.TrimSpace(key))) {
				return false
			}
		}
	}
	return true
}

var validKeyword = regexp.MustCompile(`^[A-Za-z_]\w*$`)
