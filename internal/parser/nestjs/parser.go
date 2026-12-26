package nestjs

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/affected"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

const maxDepth = 64

// Parser statically analyzes NestJS TypeScript controllers.
type Parser struct{}

func New() *Parser { return &Parser{} }

type tsField struct {
	name     string
	typ      string
	optional bool
	required bool
	apiName  string
}

type tsType struct {
	name   string
	kind   string // class, interface
	bases  []dtoBase
	fields []tsField
	file   string
}

type methodRoute struct {
	controller string
	handler    string
	method     string
	path       string
	patterns   map[string]string
	file       string
	line       int
	params     string
	returnType string
	okType     string
	statusCode string
}

func (p *Parser) Parse(srcDir string) (*ir.Contract, error) {
	idx, routes, err := p.scanDir(srcDir)
	if err != nil {
		return nil, err
	}
	return &ir.Contract{Endpoints: buildEndpoints(idx, routes)}, nil
}

func (p *Parser) ParseChanged(srcDir string, changedFiles []string) (*ir.Contract, error) {
	dset, err := pathnorm.DirtySet(srcDir, changedFiles, ".ts")
	if err != nil {
		return nil, err
	}
	if len(dset) == 0 {
		return &ir.Contract{}, nil
	}
	idx, routes, err := p.scanDir(srcDir)
	if err != nil {
		return nil, err
	}
	var picked []methodRoute
	for _, r := range routes {
		if dset[pathnorm.FileKey(r.file)] || routeUsesDirtyTypes(r, idx, dset) {
			picked = append(picked, r)
		}
	}
	return &ir.Contract{Endpoints: buildEndpoints(idx, picked)}, nil
}

func (p *Parser) scanDir(srcDir string) (map[string]*tsType, []methodRoute, error) {
	srcDir, err := pathnorm.AbsNorm(srcDir)
	if err != nil {
		return nil, nil, err
	}
	idx := map[string]*tsType{}
	var routes []methodRoute
	err = filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			if info != nil && skipDir(info.Name()) {
				return filepath.SkipDir
			}
			return err
		}
		if !strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".d.ts") ||
			strings.HasSuffix(path, ".spec.ts") || strings.HasSuffix(path, ".test.ts") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		src := string(data)
		path = pathnorm.FileKey(path)
		parseTypes(src, path, idx)
		routes = append(routes, parseController(src, path)...)
		return nil
	})
	return idx, routes, err
}

func skipDir(name string) bool {
	switch name {
	case ".git", "node_modules", "dist", "build":
		return true
	}
	return false
}

var typeRe = regexp.MustCompile(`\b(?:export\s+)?(?:abstract\s+)?(class|interface)\s+(\w+)(?:\s+extends\s+([\w<>,\s]+))?`)

func parseTypes(src, file string, idx map[string]*tsType) {
	for _, m := range typeRe.FindAllStringSubmatchIndex(activeSource(src), -1) {
		tt := &tsType{name: src[m[4]:m[5]], kind: src[m[2]:m[3]], file: file}
		if m[6] >= 0 {
			if mappedCall.MatchString(src[m[6]:]) {
				tt.bases = mappedBases(src[m[6]:], 0)
			} else {
				for _, b := range strings.Split(src[m[6]:m[7]], ",") {
					b = strings.TrimSpace(strings.Split(b, "<")[0])
					if b != "" {
						tt.bases = append(tt.bases, dtoBase{name: b})
					}
				}
			}
		}
		body := extractTypeBodyLex(src[m[0]:], src[m[0]:m[1]])
		tt.fields = parseTSFields(body)
		idx[tt.name] = tt
	}
}

var tsFieldLine = regexp.MustCompile(`^(?:(?:public|private|protected|readonly)\s+)*([A-Za-z_]\w*[?!]?)\s*:\s*([^=;]+)`)

func parseTSFields(body string) []tsField {
	var out []tsField
	var pending []string
	for _, line := range strings.Split(strings.ReplaceAll(body, ";", ";\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") || strings.HasPrefix(line, "*") {
			continue
		}
		if strings.HasPrefix(line, "@") {
			pending = append(pending, line)
			continue
		}
		if strings.ContainsAny(line, "(){}") {
			continue
		}
		m := tsFieldLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		namePart := strings.TrimSpace(m[1])
		typ := strings.TrimSpace(m[2])
		if i := strings.Index(typ, "//"); i >= 0 {
			typ = strings.TrimSpace(typ[:i])
		}
		if i := strings.IndexAny(typ, "=;"); i >= 0 {
			typ = strings.TrimSpace(typ[:i])
		}
		opt := strings.Contains(namePart, "?")
		name := strings.TrimRight(namePart, "?!")
		f := tsField{name: name, typ: typ, optional: opt, required: !opt}
		deco := strings.Join(pending, " ")
		pending = nil
		if strings.Contains(deco, "@IsOptional") || strings.Contains(deco, "@ApiPropertyOptional") || strings.Contains(deco, "required: false") {
			f.required = false
		}
		if strings.Contains(deco, "@IsNotEmpty") {
			f.required = true
		}
		if strings.Contains(deco, "@ApiProperty") {
			if v := extractJSONString(deco, "name"); v != "" {
				f.apiName = v
			}
			if strings.Contains(deco, "required: true") {
				f.required = true
			}
		}
		out = append(out, f)
	}
	return out
}

var controllerClass = regexp.MustCompile(`\bclass\s+([a-zA-Z_$][\w$]*)`)
var handlerSig = regexp.MustCompile(`([a-zA-Z_$][\w$]*)\s*(?:<[^()]*>)?\s*\(`)

func parseController(src, file string) []methodRoute {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	scan := stripCommentsOnly(src)
	ctrlPaths := []string{""}
	controller := ""
	var routes []methodRoute
	methodRe := regexp.MustCompile(`@(Get|Post|Put|Delete|Patch)\s*\(`)
	lines := strings.Split(scan, "\n")
	rawLines := strings.Split(src, "\n")
	for i, line := range lines {
		if class := controllerClass.FindStringSubmatch(line); class != nil {
			controller = class[1]
		}
		if strings.Contains(line, "@Controller") {
			if parsed, ok := parseControllerDecorator(lines, i); ok {
				ctrlPaths = parsed
			}
		}
		m := methodRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		arg, ok := balancedParenContent(line[strings.Index(line, m[0])+len(m[0])-1:])
		if !ok {
			continue
		}
		methodPaths := extractQuotedPaths(arg)
		if len(methodPaths) == 0 {
			methodPaths = []string{strings.TrimSpace(arg)}
		}
		params, ret, handler := collectMethodSig(rawLines, i)
		okType := ""
		for _, l := range lines[max(0, i-3):i] {
			if strings.Contains(l, "@ApiOkResponse") {
				okType = extractTypeFromDeco(l)
			}
		}
		for _, cp := range ctrlPaths {
			for _, mp := range methodPaths {
				routes = append(routes, methodRoute{
					method:     strings.ToUpper(m[1]),
					path:       ir.JoinPaths(cp, mp),
					controller: controller, handler: handler,
					file:       file,
					line:       i + 1,
					params:     params,
					returnType: ret,
					okType:     okType,
					statusCode: handlerStatus(lines, i),
				})
			}
		}
	}
	return routes
}

var (
	reCtrlQuoted  = regexp.MustCompile(`['"\x60]([^'"\x60]*)['"\x60]`)
	reCtrlObjPath = regexp.MustCompile(`\bpath\s*:\s*(\[[^\]]*\]|['"\x60][^'"\x60]*['"\x60])`)
)

func parseControllerDecorator(lines []string, startIdx int) ([]string, bool) {
	idx := strings.Index(lines[startIdx], "@Controller")
	if idx < 0 {
		return nil, false
	}
	var buf strings.Builder
	buf.WriteString(lines[startIdx][idx:])
	for j := startIdx + 1; j < len(lines) && j <= startIdx+15; j++ {
		s := buf.String()
		if lp := strings.IndexByte(s, '('); lp >= 0 {
			if _, ok := balancedParenContent(s[lp:]); ok {
				break
			}
		}
		buf.WriteByte(' ')
		buf.WriteString(lines[j])
	}
	full := buf.String()
	lp := strings.IndexByte(full, '(')
	if lp < 0 {
		return nil, false
	}
	arg, ok := balancedParenContent(full[lp:])
	if !ok {
		return nil, false
	}
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return []string{""}, true
	}
	// Object form: @Controller({ path: 'items', version: '1' }) or @Controller({ path: ['items', 'goods'] })
	if strings.HasPrefix(arg, "{") {
		if pm := reCtrlObjPath.FindStringSubmatch(arg); len(pm) > 1 {
			return extractQuotedPaths(pm[1]), true
		}
		return []string{""}, true
	}
	// Array form: @Controller(['items', 'goods'])
	if strings.HasPrefix(arg, "[") {
		paths := extractQuotedPaths(arg)
		if len(paths) == 0 {
			return []string{""}, true
		}
		return paths, true
	}
	// String form: @Controller('items')
	paths := extractQuotedPaths(arg)
	if len(paths) == 0 {
		return []string{""}, true
	}
	return paths, true
}

func balancedParenContent(s string) (string, bool) {
	if len(s) == 0 || s[0] != '(' {
		return "", false
	}
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return s[1:i], true
			}
		}
	}
	return "", false
}

func extractQuotedPaths(raw string) []string {
	var out []string
	for _, m := range reCtrlQuoted.FindAllStringSubmatch(raw, -1) {
		out = append(out, m[1])
	}
	return out
}

var httpCodeDecorator = regexp.MustCompile(`@HttpCode\s*\(\s*([\w.]+)\s*\)`)

// Restrict decorators to the current handler, regardless of decorator order.
func handlerStatus(lines []string, i int) string {
	start := i
	for start > 0 && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "@") && !strings.Contains(lines[start-1], "{") {
		start--
	}
	for j := start; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "@") {
			break
		}
		if match := httpCodeDecorator.FindStringSubmatch(line); match != nil {
			return httpstatus.Resolve(match[1])
		}
		if strings.Contains(line, "{") {
			break
		}
	}
	return ""
}

func collectMethodSig(lines []string, decoLine int) (params, ret, handler string) {
	start := decoLine + 1
	for start < len(lines) && start < decoLine+20 {
		trim := strings.TrimSpace(lines[start])
		if trim == "" || strings.HasPrefix(trim, "@") {
			start++
			continue
		}
		if strings.Contains(trim, "(") {
			break
		}
		start++
	}
	if start >= len(lines) {
		return "", "", ""
	}
	var b strings.Builder
	for k := start; k < len(lines) && k < start+20; k++ {
		line := lines[k]
		b.WriteString(line)
		b.WriteByte(' ')
		if strings.Contains(line, ")") {
			if strings.Contains(line, "{") || strings.Contains(line, "=>") {
				break
			}
			if k+1 < len(lines) && strings.Contains(strings.TrimSpace(lines[k+1]), "{") {
				break
			}
		}
		if strings.Contains(line, "{") && strings.Contains(line, ")") {
			break
		}
	}
	sig := b.String()
	if match := handlerSig.FindStringSubmatch(sig); match != nil {
		handler = match[1]
	}
	if p := strings.Index(sig, "("); p >= 0 {
		end := readBalancedParen(sig, p)
		params = sig[p:end]
		rest := strings.TrimSpace(sig[end:])
		if j := strings.Index(rest, ":"); j >= 0 && strings.Contains(rest[:j], "->") == false {
			// skip
		}
		if i := strings.Index(rest, "->"); i >= 0 {
			typ := strings.TrimSpace(rest[i+2:])
			if j := strings.IndexAny(typ, "{;"); j >= 0 {
				typ = typ[:j]
			}
			ret = strings.TrimSpace(typ)
		} else if rt := extractTSReturnAfterParen(sig); rt != "" {
			ret = rt
		}
	}
	return params, ret, handler
}

func buildEndpoints(idx map[string]*tsType, routes []methodRoute) []ir.Endpoint {
	var eps []ir.Endpoint
	seen := map[string]bool{}
	for _, r := range expandRouteTemplates(routes) {
		full := r.path
		key := r.method + " " + full
		if seen[key] {
			continue
		}
		seen[key] = true
		ep := ir.Endpoint{
			Method:     r.method,
			Path:       ir.NormalizeHTTPPath(full),
			Controller: r.controller, MethodName: r.handler,
			SourceFile: r.file,
			Line:       r.line,
		}
		parseMethodParams(idx, r, &ep)
		rt := r.okType
		if rt == "" {
			rt = unwrapPromise(r.returnType)
		}
		var response *ir.Schema
		if rt != "void" {
			response = &ir.Schema{Type: "object"}
			if rt != "" {
				if sch := typeSchema(idx, rt, map[string]bool{}, 0); sch != nil {
					response = sch
				}
			}
		}
		httpstatus.Set(&ep, r.statusCode, response)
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

func parseMethodParams(idx map[string]*tsType, r methodRoute, ep *ir.Endpoint) {
	line := r.params
	if fields := bodyFields.FindAllStringSubmatch(line, -1); len(fields) > 0 && !strings.Contains(line, "@Body()") {
		ep.RequestBody = &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
		for _, field := range fields {
			// A property selector reads a key. Without a validation rule
			// it does not establish that the key must be present.
			if sch := typeSchema(idx, field[2], map[string]bool{}, 0); sch != nil {
				ep.RequestBody.Properties[field[1]] = sch
			}
		}
	} else if typ := paramType(line, "@Body()"); typ != "" {
		ep.RequestBody = typeSchema(idx, typ, map[string]bool{}, 0)
	} else if typ := paramType(line, "@Body("); typ != "" {
		ep.RequestBody = typeSchema(idx, typ, map[string]bool{}, 0)
	}
	// A route parameter exists even when the handler never reads it with @Param.
	pathnorm.BindPathParams(ep, r.patterns)
	if strings.Contains(line, "@Query()") {
		if typ := paramType(line, "@Query()"); typ != "" {
			if sch := typeSchema(idx, typ, map[string]bool{}, 0); sch != nil && sch.Properties != nil {
				ep.AppendQueryFields(sch.Properties)
			}
		}
	}
	queryRe := regexp.MustCompile(`@Query\s*\(\s*['"]([^'"]+)['"]\s*\)\s*(\w+)\??\s*:\s*([^,);]+)`)
	for _, m := range queryRe.FindAllStringSubmatch(line, -1) {
		n, typ := m[1], strings.TrimSpace(m[3])
		opt := strings.Contains(m[0], m[2]+"?")
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: n, In: "query", Required: !opt, Schema: paramSchema(idx, typ)})
	}
	headersRe := regexp.MustCompile(`@Headers\s*\(\s*['"]([^'"]+)['"]`)
	for _, m := range headersRe.FindAllStringSubmatch(line, -1) {
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: m[1], In: "header", Schema: &ir.Schema{Type: "string"}})
	}
}

func typeSchema(idx map[string]*tsType, name string, visited map[string]bool, depth int) *ir.Schema {
	if depth > maxDepth || name == "" {
		return nil
	}
	name = strings.TrimSpace(name)
	if inner, ok := unwrapGeneric(name, "Promise"); ok {
		return typeSchema(idx, inner, visited, depth+1)
	}
	if inner, ok := unwrapGeneric(name, "Array"); ok {
		return &ir.Schema{Type: "array", Items: typeSchema(idx, inner, visited, depth+1)}
	}
	if inner, ok := unwrapGeneric(name, "Result"); ok {
		return typeSchema(idx, inner, visited, depth+1)
	}
	if strings.HasSuffix(name, "[]") {
		inner := strings.TrimSuffix(name, "[]")
		return &ir.Schema{Type: "array", Items: typeSchema(idx, inner, visited, depth+1)}
	}
	if strings.Contains(name, "|") {
		name = strings.TrimSpace(strings.Split(name, "|")[0])
	}
	tt := idx[name]
	if tt == nil {
		return primitive(name)
	}
	if visited[name] {
		return &ir.Schema{Type: "object"}
	}
	visited[name] = true
	defer delete(visited, name)
	sch := &ir.Schema{Name: tt.name, Type: "object", Properties: map[string]*ir.Schema{}}
	for _, b := range tt.bases {
		base := typeSchema(idx, b.name, visited, depth+1)
		if base == nil {
			continue
		}
		for _, op := range b.transforms {
			op.apply(base.Properties)
		}
		mergeProps(sch, base)
	}
	for _, f := range tt.fields {
		key := f.name
		if f.apiName != "" {
			key = f.apiName
		}
		prop := typeSchema(idx, f.typ, visited, depth+1)
		if prop == nil {
			prop = primitive(f.typ)
		}
		prop.Required = f.required && !f.optional
		sch.Properties[key] = prop
	}
	return sch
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
	t = strings.ToLower(t)
	switch {
	case strings.Contains(t, "string"):
		return &ir.Schema{Type: "string"}
	case strings.Contains(t, "number"):
		return &ir.Schema{Type: "number"}
	case strings.Contains(t, "boolean"):
		return &ir.Schema{Type: "boolean"}
	default:
		return &ir.Schema{Type: "object"}
	}
}

func extractTypeBody(src, decl string) string {
	i := strings.Index(src, decl)
	if i < 0 {
		return ""
	}
	rest := src[i+len(decl):]
	j := strings.Index(rest, "{")
	if j < 0 {
		return ""
	}
	depth := 0
	for k := j; k < len(rest); k++ {
		switch rest[k] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return rest[j+1 : k]
			}
		}
	}
	return ""
}

func between(s, a, b string) string {
	i := strings.Index(s, a)
	if i < 0 {
		return ""
	}
	s = s[i+len(a):]
	j := strings.Index(s, b)
	if j < 0 {
		return ""
	}
	return s[:j]
}

func paramType(line, deco string) string {
	i := strings.Index(line, deco)
	if i < 0 {
		return ""
	}
	rest := strings.TrimSpace(line[i+len(deco):])
	if j := strings.Index(rest, ":"); j >= 0 {
		typ := strings.TrimSpace(rest[j+1:])
		typ = strings.Split(typ, ",")[0]
		typ = strings.Split(typ, ")")[0]
		typ = strings.Trim(typ, " );{}")
		return typ
	}
	return ""
}

func extractJSONString(s, key string) string {
	i := strings.Index(s, key+":")
	if i < 0 {
		return ""
	}
	rest := s[i+len(key)+1:]
	for _, q := range []string{`"`, `'`} {
		if strings.HasPrefix(strings.TrimSpace(rest), q) {
			rest = strings.TrimSpace(rest)[1:]
			if j := strings.Index(rest, q); j >= 0 {
				return rest[:j]
			}
		}
	}
	return ""
}

func extractTypeFromDeco(line string) string {
	if strings.Contains(line, "type:") {
		rest := strings.Split(line, "type:")[1]
		rest = strings.Trim(rest, " })")
		fields := strings.Fields(rest)
		if len(fields) > 0 {
			return strings.Trim(fields[0], " ")
		}
	}
	return ""
}

func unwrapPromise(t string) string {
	if inner, ok := unwrapGeneric(strings.TrimSpace(t), "Promise"); ok {
		return inner
	}
	return strings.TrimSpace(t)
}

func unwrapGeneric(name, prefix string) (string, bool) {
	tag := prefix + "<"
	if !strings.HasPrefix(name, tag) || !strings.HasSuffix(name, ">") {
		return "", false
	}
	inner := name[len(tag):]
	depth := 1
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 {
				return inner[:i], true
			}
		}
	}
	return "", false
}

func paramSchema(idx map[string]*tsType, t string) *ir.Schema {
	t = strings.TrimSpace(t)
	if t == "" {
		return &ir.Schema{Type: "string"}
	}
	if sch := typeSchema(idx, t, map[string]bool{}, 0); sch != nil {
		return sch
	}
	return primitive(t)
}

func routeUsesDirtyTypes(r methodRoute, idx map[string]*tsType, dset map[string]bool) bool {
	forward := map[string][]string{}
	for name, tt := range idx {
		for _, b := range tt.bases {
			forward[name] = append(forward[name], b.name)
		}
		for _, f := range tt.fields {
			forward[name] = append(forward[name], strings.TrimSuffix(strings.TrimSpace(f.typ), "[]"))
		}
	}
	seeds := map[string]bool{}
	for n, tt := range idx {
		if dset[pathnorm.FileKey(tt.file)] {
			seeds[n] = true
		}
	}
	aff := affected.Propagate(seeds, affected.Reverse(forward))
	check := func(raw string) bool {
		for _, n := range peelTSRefs(raw) {
			if aff[n] {
				return true
			}
		}
		return false
	}
	if check(r.okType) || check(unwrapPromise(r.returnType)) {
		return true
	}
	if typ := paramType(r.params, "@Body()"); typ != "" && check(typ) {
		return true
	}
	for _, field := range bodyFields.FindAllStringSubmatch(r.params, -1) {
		if check(field[2]) {
			return true
		}
	}
	if typ := paramType(r.params, "@Query()"); typ != "" && check(typ) {
		return true
	}
	return false
}

func extractTSReturnAfterParen(sig string) string {
	p := strings.Index(sig, "(")
	if p < 0 {
		return ""
	}
	end := readBalancedParen(sig, p)
	rest := strings.TrimSpace(sig[end:])
	if !strings.HasPrefix(rest, ":") {
		return ""
	}
	rest = strings.TrimSpace(rest[1:])
	stop := len(rest)
	if j := strings.Index(rest, "{"); j >= 0 {
		stop = j
	}
	return strings.TrimSpace(rest[:stop])
}

func peelTSRefs(raw string) []string {
	var names []string
	raw = strings.TrimSpace(raw)
	for raw != "" {
		changed := false
		if inner, ok := unwrapGeneric(raw, "Promise"); ok {
			raw = inner
			changed = true
		}
		if inner, ok := unwrapGeneric(raw, "Array"); ok {
			raw = inner
			changed = true
		}
		if inner, ok := unwrapGeneric(raw, "Result"); ok {
			raw = inner
			changed = true
		}
		if strings.HasSuffix(raw, "[]") {
			raw = strings.TrimSuffix(raw, "[]")
			changed = true
		}
		if !changed {
			names = append(names, strings.TrimSpace(raw))
			break
		}
	}
	return names
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
