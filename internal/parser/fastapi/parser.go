package fastapi

import (
	"cmp"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/affected"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/mounts"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
	"github.com/tangchengxiang666/DocSync/internal/parser/pymounts"
)

const maxDepth = 64

// Parser statically analyzes FastAPI Python sources.
type Parser struct{}

func New() *Parser { return &Parser{} }

type pyField struct {
	name                             string
	alias, validation, serialization string
	preferGenerator                  bool
	computed, excluded               bool
	defaultValue                     any
	typ                              string
	required                         bool
}

type pyClass struct {
	name      string
	bases     []string
	fields    []pyField
	file      string
	generator *aliasGenerator
	split     bool
}

type routeInfo struct {
	handler       string
	method        string
	path          string
	routerVar     string
	responseModel string
	responseMedia string
	statusCode    string
	dependencies  []string
	modelDeps     []string
	keys          []ir.SecurityRequirement
	file          string
	line          int
	params        []string
	funcLine      int
}

func (p *Parser) Parse(srcDir string) (*ir.Contract, error) {
	return parse(srcDir, nil)
}

func (p *Parser) ParseChanged(srcDir string, changedFiles []string) (*ir.Contract, error) {
	if len(changedFiles) == 0 {
		return &ir.Contract{}, nil
	}
	return parse(srcDir, changedFiles)
}

func parse(srcDir string, changed []string) (*ir.Contract, error) {
	srcDir, err := pathnorm.AbsNorm(srcDir)
	if err != nil {
		return nil, err
	}
	files, err := collectPyFiles(srcDir)
	if err != nil {
		return nil, err
	}
	raw := map[string]*pyClass{}
	sources := make(map[string]string, len(files))
	var paths []string
	var routes []routeInfo
	for _, f := range files {
		paths = append(paths, f.path)
		sources[f.path] = f.src
		parseAllClasses(f.src, f.path, raw)
		routes = append(routes, parseRoutesAdvanced(f.src, f.path)...)
	}
	var dirty map[string]bool
	if changed != nil {
		dirty = pathnorm.MatchChangedFiles(srcDir, paths, changed)
		if len(dirty) == 0 {
			return &ir.Contract{}, nil
		}
	}
	idx := resolveModelClasses(raw)
	prepareModels(idx)
	graph := pymounts.FastAPI(paths, sources)
	deps := indexDependencies(sources)
	var mounted []routeInfo
	var affectedNames map[string]bool
	if dirty != nil {
		affectedNames = dirtyModels(idx, dirty)
	}
	for _, r := range routes {
		filter := dirty
		depChanged := deps.expand(&r, dirty, idx)
		if dirty != nil && !dirty[r.file] && (depChanged || routeUsesDirtyModels(r, affectedNames)) {
			filter = nil
		}
		for _, prefix := range graph.Prefixes(mounts.Node{File: r.file, Name: r.routerVar}, filter) {
			route := r
			route.path = ir.JoinPaths(prefix, r.path)
			mounted = append(mounted, route)
		}
	}
	return &ir.Contract{Endpoints: buildEndpoints(idx, mounted)}, nil
}

func skipPyDir(name string) bool {
	switch name {
	case ".git", "__pycache__", ".venv", "venv", "site-packages":
		return true
	}
	return false
}

var classRe = regexp.MustCompile(`(?m)^class\s+(\w+)\s*\(([^)]*)\)\s*:`)

func parseFields(body string, imports pymounts.Imports) []pyField {
	var fields []pyField
	level := -1
	var computed *pyField
	for body != "" {
		line, restOfBody, _ := strings.Cut(body, "\n")
		body = restOfBody
		indent := indentOf(line)
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if level < 0 {
			level = indent
		}
		if indent != level {
			continue
		}
		if strings.HasPrefix(line, "@") {
			name, _, _ := strings.Cut(line[1:], "(")
			switch imports.Expand(strings.TrimSpace(name)) {
			case "computed_field", "pydantic.computed_field", "pydantic.fields.computed_field":
				computed = &pyField{computed: true, required: true}
				if open := strings.IndexByte(line, '('); open >= 0 {
					args := fieldArguments(line, open, &body)
					computed.readField(args, false)
					computed.typ = keywordValue(args, "return_type")
				}
			}
			continue
		}
		if computed != nil {
			if strings.HasPrefix(line, "def ") && strings.Contains(line, "(") && !strings.Contains(line, ")") {
				for body != "" && !strings.Contains(line, ")") {
					next, rest, _ := strings.Cut(body, "\n")
					if strings.TrimSpace(next) != "" && indentOf(next) < level {
						break
					}
					line += " " + strings.TrimSpace(next)
					body = rest
				}
			}
			if m := computedMethod.FindStringSubmatch(line); m != nil {
				computed.name = m[1]
				if computed.typ == "" {
					computed.typ = strings.Trim(strings.TrimSpace(m[2]), `"'`)
				}
				if computed.typ == "" {
					computed.typ = "Any"
				}
				fields = append(fields, *computed)
			}
			computed = nil
		}
		key, decl, ok := strings.Cut(line, ":")
		name := strings.TrimSpace(key)
		if !ok || !validKeyword.MatchString(name) || name == "model_config" {
			continue
		}
		typ, rhs, assigned := cutTopLevel(decl, '=')
		rhs = strings.TrimSpace(rhs)
		pf := pyField{name: name, typ: strings.TrimSpace(typ), required: !assigned || rhs == "...", defaultValue: literalDefault(rhs)}
		pf.readMetadata(!assigned)
		if loc := fieldCall.FindStringIndex(rhs); loc != nil {
			pf.readField(fieldArguments(rhs, loc[1]-1, &body), true)
		}
		fields = append(fields, pf)
	}
	return fields
}

var computedMethod = regexp.MustCompile(`^def\s+(\w+)\s*\([^)]*\)\s*(?:->\s*([^:]+))?\s*:`)

// Consume only the lines belonging to this Field or computed_field call.
func fieldArguments(line string, open int, rest *string) string {
	if args, _, ok := cutTopLevel(line[open+1:], ')'); ok {
		return args
	}
	args, tail, ok := cutTopLevel(line[open+1:]+"\n"+*rest, ')')
	if !ok {
		return ""
	}
	_, *rest, _ = strings.Cut(tail, "\n")
	return args
}

// Starlette converters affect matching, not the OpenAPI parameter name.
var pathConverter = regexp.MustCompile(`\{([a-zA-Z_]\w*):\w+\}`)

func buildEndpoints(idx map[string]*pyClass, routes []routeInfo) []ir.Endpoint {
	var eps []ir.Endpoint
	seen := map[string]bool{}
	for _, r := range routes {
		full := pathConverter.ReplaceAllString(r.path, "{$1}")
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
			Security:   r.keys,
			Line:       r.line,
		}
		response := &ir.Schema{Type: "object"}
		if r.responseMedia != "" {
			// A text response class determines the wire type even when the
			// handler has an object annotation or no annotation at all.
			response = &ir.Schema{Type: "string"}
		} else if r.responseModel != "" {
			if sch := modelSchema(idx, strings.TrimSpace(r.responseModel), map[string]bool{}, 0, outputModel); sch != nil {
				response = sch
			} else {
				switch r.responseModel {
				case "str", "int", "float", "bool":
					response = primitive(r.responseModel)
				}
			}
		}
		code := cmp.Or(r.statusCode, "200")
		httpstatus.Set(&ep, code, response)
		ep.SetResponseContentType(code, r.responseMedia)
		bindParameters(idx, r.params, r.modelDeps, &ep)
		ep.EnsurePathParams()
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

func modelSchema(idx map[string]*pyClass, name string, visited map[string]bool, depth int, mode modelMode) *ir.Schema {
	if depth > maxDepth || name == "" {
		return nil
	}
	name = strings.TrimPrefix(annotationType(name), "typing.")
	resolve := func(typ string) *ir.Schema {
		if s := modelSchema(idx, typ, visited, depth+1, mode); s != nil {
			return s
		}
		return primitive(typ)
	}
	// Split only outer alternatives: a union may itself be a list item or a map value.
	if _, _, ok := cutTopLevel(name, '|'); ok {
		var parts []string
		for name != "" {
			var first string
			first, name, _ = cutTopLevel(name, '|')
			parts = append(parts, strings.TrimSpace(first))
		}
		return pythonUnion(parts, resolve)
	}
	base, args, ok := strings.Cut(name, "[")
	if ok && strings.HasSuffix(args, "]") {
		parts := splitParamsAware(strings.TrimSuffix(args, "]"))
		switch base {
		case "list", "List", "set", "Set", "frozenset", "FrozenSet", "Sequence":
			if len(parts) == 1 {
				return &ir.Schema{Type: "array", Items: resolve(parts[0])}
			}
		case "dict", "Dict", "Mapping", "MutableMapping":
			if len(parts) == 2 {
				return &ir.Schema{Type: "object", AdditionalProperties: resolve(parts[1])}
			}
		case "Optional":
			if len(parts) == 1 {
				return pythonUnion([]string{parts[0], "None"}, resolve)
			}
		case "Union":
			return pythonUnion(parts, resolve)
		}
	}
	switch name {
	case "dict", "Dict":
		return &ir.Schema{Type: "object"}
	case "list", "List", "set", "Set":
		return &ir.Schema{Type: "array", Items: &ir.Schema{Type: "any"}}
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
	if pc.split {
		if mode == outputModel {
			sch.Name += "-Output"
		} else {
			sch.Name += "-Input"
		}
	}
	for _, f := range pc.fields {
		if mode == inputModel && f.computed || mode == outputModel && f.excluded {
			continue
		}
		key := f.validation
		if mode == outputModel {
			key = f.serialization
		}
		prop := resolve(f.typ)
		// Pydantic v2 treats nullability and the presence of a default independently.
		prop.Required = f.required
		prop.ReadOnly = f.computed
		prop.Default = f.defaultValue
		sch.Properties[key] = prop
	}
	return sch
}

func pythonUnion(types []string, resolve func(string) *ir.Schema) *ir.Schema {
	var parts []*ir.Schema
	nullable := false
	for _, typ := range types {
		if typ == "None" {
			nullable = true
			continue
		}
		parts = append(parts, resolve(typ))
	}
	s := ir.Union(parts)
	if nullable {
		s.Nullable = true
		s.Name = ""
	}
	return s
}

func primitive(t string) *ir.Schema {
	t = strings.ToLower(strings.TrimSpace(t))
	switch t {
	case "any", "typing.any":
		return &ir.Schema{Type: "any"}
	case "int", "strictint", "positiveint", "negativeint":
		return &ir.Schema{Type: "integer"}
	case "float", "strictfloat", "decimal":
		return &ir.Schema{Type: "number"}
	case "bool", "strictbool":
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

func isPydanticModel(idx map[string]*pyClass, typ string) bool {
	_, ok := idx[baseModelName(typ)]
	return ok
}

// Keep the full signature for FastAPI metadata, but resolve schemas and
// incremental dependencies from Annotated's first argument. Metadata may
// itself contain keyword arguments, nested types and quoted commas.
func annotationType(raw string) string {
	t := strings.TrimSpace(raw)
	for {
		head, rest, ok := strings.Cut(t, "[")
		if !ok || (head != "Annotated" && head != "typing.Annotated" && head != "typing_extensions.Annotated") {
			break
		}
		end := strings.LastIndexByte(rest, ']')
		if end < 0 {
			break
		}
		args := splitParamsAware(rest[:end])
		if len(args) < 2 {
			break
		}
		t = args[0]
	}
	typ, _, _ := cutTopLevel(t, '=')
	return strings.TrimSpace(typ)
}

func baseModelName(t string) string {
	t = annotationType(t)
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

var modelIdent = regexp.MustCompile(`\b[a-zA-Z_]\w*\b`)

func modelDependents(idx map[string]*pyClass) map[string][]string {
	forward := map[string][]string{}
	for name, pc := range idx {
		for _, b := range pc.bases {
			if b != "" && b != "BaseModel" {
				forward[name] = append(forward[name], b)
			}
		}
		for _, f := range pc.fields {
			forward[name] = append(forward[name], modelIdent.FindAllString(annotationType(f.typ), -1)...)
		}
	}
	return affected.Reverse(forward)
}

func dirtyModels(idx map[string]*pyClass, dset map[string]bool) map[string]bool {
	seeds := map[string]bool{}
	for n, pc := range idx {
		if dset[pc.file] {
			seeds[n] = true
		}
	}
	return affected.Propagate(seeds, modelDependents(idx))
}

func routeUsesDirtyModels(r routeInfo, affectedNames map[string]bool) bool {
	names := modelIdent.FindAllString(r.responseModel, -1)
	names = append(names, r.modelDeps...)
	for _, ps := range r.params {
		if _, typ, ok := strings.Cut(ps, ":"); ok {
			names = append(names, modelIdent.FindAllString(annotationType(typ), -1)...)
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
