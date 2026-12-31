package aspnet

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
	"github.com/tangchengxiang666/DocSync/internal/parser/source"
)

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

var skipDirs = map[string]bool{
	".git": true, "bin": true, "obj": true, "node_modules": true,
}

var (
	reActionAlias   = regexp.MustCompile(`\[ActionName\s*\(\s*"([^"]+)"\s*\)\]`)
	reActionName    = regexp.MustCompile(`\bpublic\s+[^(){};=\[\]]+?\s+([A-Za-z_]\w*)\s*\(`)
	reApiController = regexp.MustCompile(`\[ApiController\]`)
	reClassRoute    = regexp.MustCompile(`\[Route\s*\(\s*@?"([^"]+)"\s*\)\]`)
	reHttpVerb      = regexp.MustCompile(`\[(HttpGet|HttpPost|HttpPut|HttpDelete|HttpPatch|HttpHead|HttpOptions)(?:\(\s*@?"([^"]*)"\s*\))?\]`)
	reClassDecl     = regexp.MustCompile(`(?:public|internal)\s+(?:(?:static|abstract|partial|sealed)\s+)*class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reRecordDecl    = regexp.MustCompile(`(?:public|internal)\s+(?:(?:partial|sealed|abstract)\s+)*record\s+(?:class\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	reJSONResult    = regexp.MustCompile(`\b(?:ActionResult|Task|ValueTask)\s*<`)
)

type Parser struct{}

func New() *Parser { return &Parser{} }

func (p *Parser) Name() string { return "aspnet" }

func (p *Parser) Parse(srcDir string) (*ir.Contract, error) {
	files, err := collectCS(srcDir)
	if err != nil {
		return nil, err
	}
	return p.build(files, nil)
}

func (p *Parser) ParseChanged(srcDir string, changed []string) (*ir.Contract, error) {
	files, err := collectCS(srcDir)
	if err != nil {
		return nil, err
	}
	dset, err := pathnorm.DirtySet(srcDir, changed, ".cs")
	if err != nil {
		return nil, err
	}
	if len(dset) == 0 {
		return &ir.Contract{}, nil
	}
	return p.build(files, dset)
}

func collectCS(srcDir string) ([]string, error) {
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
		if strings.HasSuffix(strings.ToLower(fi.Name()), ".cs") {
			files = append(files, filepath.Clean(path))
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func (p *Parser) build(files []string, dirty map[string]bool) (*ir.Contract, error) {
	models := map[string]*ir.Schema{}
	queries := newBindingIndex()
	sources := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		sources[f] = source.CSharp(string(b))
		queries.collectEnums(sources[f])
		if queries.collectJSONOptions(sources[f]) && dirty[pathnorm.FileKey(f)] {
			dirty = nil
		}
	}
	for _, f := range files {
		parseModels(sources[f], models, queries)
	}
	var routes []ir.Endpoint
	for _, f := range files {
		text := sources[f]
		if !reApiController.MatchString(text) && !strings.Contains(text, "ControllerBase") {
			continue
		}
		routes = append(routes, parseControllerFile(f, text, models, queries)...)
	}
	return &ir.Contract{Endpoints: dedupe(filterByDirty(routes, dirty))}, nil
}

func parseModels(text string, models map[string]*ir.Schema, queries *bindingIndex) {
	decls := reModelDecl.FindAllStringSubmatchIndex(text, -1)
	for i, d := range decls {
		n := 2
		if d[n] < 0 {
			n = 4
		}
		name := text[d[n]:d[n+1]]
		end := len(text)
		if i+1 < len(decls) {
			end = decls[i+1][0]
		}
		body := text[d[1]:end]
		model := &ir.Schema{Type: "object", Name: name, Properties: map[string]*ir.Schema{}}
		models[name] = model
		queries.models[name] = &queryModel{}
		if n == 4 {
			parseRecordPrimaryCtor(strings.TrimSpace(body), model, queries)
		}
		// Query and form binding use CLR names and their own attributes.
		for _, m := range reQueryProp.FindAllStringSubmatch(body, -1) {
			queries.add(name, m[1], m[2], m[3])
		}
		for _, m := range jsonProperty.FindAllStringSubmatch(body, -1) {
			attrs, typ, field := m[1], m[2], m[3]
			if ignoredJSONProperty(attrs) {
				continue
			}
			model.Properties[queries.jsonName(field, attrs)] = queries.wireType(typ, true, attrs)
		}
	}
}

func parseControllerFile(file, text string, models map[string]*ir.Schema, queries *bindingIndex) []ir.Endpoint {
	lines := strings.Split(text, "\n")
	classRoute := ""
	controller := ""
	apiController := false
	var routes, optional []ir.Endpoint
	for i, line := range lines {
		ln := i + 1
		trim := strings.TrimSpace(line)
		if m := reClassDecl.FindStringSubmatch(trim); m != nil {
			controller = m[1]
			attrs := declarationAttributes(lines, i)
			apiController = reApiController.MatchString(attrs)
			classRoute = routeAttribute(attrs)
		}
		if m := reHttpVerb.FindStringSubmatch(trim); m != nil {
			method := strings.ToUpper(strings.TrimPrefix(m[1], "Http"))
			sigLine := joinMethodSignature(lines, i)
			var handler, args string
			if match := reActionName.FindStringSubmatchIndex(sigLine); match != nil {
				handler = sigLine[match[2]:match[3]]
				args, _ = parameterList(sigLine[match[1]-1:])
			}
			action := routeActionName(handler, sigLine, lines[:i])
			route := m[2]
			if route == "" {
				// An action's [Route] may precede or follow a bare HTTP
				// attribute, and never changes the next action's prefix.
				route = routeAttribute(declarationAttributes(lines, i) + sigLine)
			}
			template := actionTemplate(classRoute, route, controller, action)
			ep := ir.Endpoint{Method: method, Path: template.paths[0], Parameters: template.params, Controller: controller, MethodName: handler, SourceFile: file, Line: ln}
			if args != "" {
				bindParameters(&ep, args, apiController, models, queries)
			}
			resp := responseSchema(sigLine, models, queries)
			codes := actionStatusCodes(lines, i)
			if len(codes) == 0 {
				httpstatus.Set(&ep, "", resp)
			}
			for _, code := range codes {
				var body *ir.Schema
				if code[0] == '2' {
					body = resp
				}
				httpstatus.Set(&ep, code, body)
			}
			pathnorm.BindPathParams(&ep, template.patterns)
			routes = append(routes, ep)
			for _, path := range template.paths[1:] {
				optional = append(optional, withoutMissingParams(ep, path))
			}
		}
	}
	// Dedupe keeps the first handler, so explicit routes precede variants.
	return append(routes, optional...)
}

func responseSchema(sig string, models map[string]*ir.Schema, queries *bindingIndex) *ir.Schema {
	if loc := reJSONResult.FindStringIndex(sig); loc != nil {
		if inner, ok := genericInner(sig, loc[1]); ok {
			return queries.bodySchema(unwrapTypeGenerics(inner), models)
		}
	}
	return nil
}

func mergePathParam(params []ir.Parameter, name string, sch *ir.Schema) []ir.Parameter {
	for i := range params {
		if params[i].In == "path" && strings.EqualFold(params[i].Name, name) {
			params[i].Schema = sch
			return params
		}
	}
	return append(params, ir.Parameter{Name: name, In: "path", Required: true, Schema: sch})
}

func joinMethodSignature(lines []string, attrIdx int) string {
	var b strings.Builder
	for j := attrIdx; j < len(lines) && j < attrIdx+40; j++ {
		line := strings.TrimSpace(lines[j])
		if j > attrIdx && reHttpVerb.MatchString(line) {
			break
		}
		b.WriteString(line)
		b.WriteByte(' ')
		if m := reActionName.FindStringIndex(b.String()); m != nil {
			if _, ok := parameterList(b.String()[m[1]-1:]); ok {
				break
			}
		}
		if strings.HasSuffix(line, ";") {
			break
		}
	}
	return b.String()
}

func csTypeSchema(raw string) *ir.Schema {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return &ir.Schema{Type: "string"}
	}
	nullable := strings.HasSuffix(raw, "?")
	raw = strings.TrimSuffix(raw, "?")
	if elem, ok := strings.CutSuffix(raw, "[]"); ok {
		return &ir.Schema{Type: "array", Items: csTypeSchema(elem), Nullable: nullable}
	}
	if open := strings.IndexByte(raw, '<'); open >= 0 {
		if inner, ok := genericInner(raw, open+1); ok {
			container := strings.TrimSpace(raw[:open])
			if i := strings.LastIndexByte(container, '.'); i >= 0 {
				container = container[i+1:]
			}
			switch container {
			case "List", "IEnumerable", "IList", "ICollection", "IReadOnlyList", "IReadOnlyCollection", "HashSet":
				return &ir.Schema{Type: "array", Items: csTypeSchema(inner), Nullable: nullable}
			case "Dictionary", "IDictionary", "IReadOnlyDictionary":
				if args := splitTopLevelCommas(inner); len(args) == 2 {
					return &ir.Schema{Type: "object", AdditionalProperties: csTypeSchema(args[1]), Nullable: nullable}
				}
			}
		}
	}
	switch raw {
	case "IFormFile", "Microsoft.AspNetCore.Http.IFormFile":
		return &ir.Schema{Type: "string", Format: "binary", Nullable: nullable}
	case "IFormFileCollection", "Microsoft.AspNetCore.Http.IFormFileCollection":
		return &ir.Schema{Type: "array", Items: csTypeSchema("IFormFile"), Nullable: nullable}
	case "int", "long", "short", "byte", "uint", "ulong":
		return &ir.Schema{Type: "integer"}
	case "float", "double", "decimal":
		return &ir.Schema{Type: "number"}
	case "bool", "boolean":
		return &ir.Schema{Type: "boolean"}
	case "Guid", "System.Guid":
		return &ir.Schema{Type: "string", Format: "uuid", Nullable: nullable}
	case "DateTime", "DateTimeOffset", "System.DateTime", "System.DateTimeOffset":
		return &ir.Schema{Type: "string", Format: "date-time", Nullable: nullable}
	case "DateOnly", "System.DateOnly":
		return &ir.Schema{Type: "string", Format: "date", Nullable: nullable}
	case "string", "String", "System.String", "char", "TimeSpan", "TimeOnly":
		s := &ir.Schema{Type: "string"}
		if nullable {
			s.Nullable = true
		}
		return s
	default:
		s := &ir.Schema{Type: "object", Name: cleanType(raw)}
		if nullable {
			s.Nullable = true
		}
		return s
	}
}

var genericWrappers = []string{
	"System.Threading.Tasks.Task<",
	"Task<",
	"System.Threading.Tasks.ValueTask<",
	"ValueTask<",
	"Microsoft.AspNetCore.Mvc.ActionResult<",
	"ActionResult<",
	"IActionResult<",
}

func unwrapTypeGenerics(t string) string {
	t = strings.TrimSpace(t)
	t = strings.TrimSuffix(t, "?")
	for {
		changed := false
		for _, w := range genericWrappers {
			if !strings.HasPrefix(t, w) {
				continue
			}
			inner, ok := genericInner(t, len(w))
			if !ok {
				continue
			}
			t = strings.TrimSpace(inner)
			t = strings.TrimSuffix(t, "?")
			changed = true
			break
		}
		if !changed {
			break
		}
	}
	if i := strings.LastIndex(t, "."); i >= 0 && !strings.Contains(t, "<") {
		t = t[i+1:]
	}
	return strings.TrimSpace(t)
}

func genericInner(s string, afterOpen int) (string, bool) {
	depth := 1
	for i := afterOpen; i < len(s); i++ {
		switch s[i] {
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 {
				return s[afterOpen:i], true
			}
		}
	}
	return "", false
}

func cleanType(t string) string {
	return unwrapTypeGenerics(t)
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

// parseRecordPrimaryCtor extracts positional record parameters, e.g.:
// public record CreateProductDto(string Name, decimal Price, string? Description);
func parseRecordPrimaryCtor(decl string, model *ir.Schema, queries *bindingIndex) {
	if !strings.HasPrefix(decl, "(") {
		return
	}
	raw, ok := parameterList(decl)
	if !ok {
		return
	}
	for _, part := range splitTopLevelCommas(raw) {
		attrs, typ, name, hasDefault := parameterParts(part)
		if name == "" {
			continue
		}
		queries.add(model.Name, attrs, typ, name)
		if ignoredJSONProperty(attrs) {
			continue
		}
		name = queries.jsonName(name, attrs)
		sch := queries.wireType(typ, true, attrs)
		sch.Nullable = strings.HasSuffix(typ, "?")
		sch.Required = !sch.Nullable && !hasDefault
		model.Properties[name] = sch
	}
}

func splitTopLevelCommas(s string) []string {
	var out []string
	depth := 0
	start := 0
	inStr := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			inStr = !inStr
		case '(', '[', '<':
			if !inStr {
				depth++
			}
		case ')', ']', '>':
			if !inStr && depth > 0 {
				depth--
			}
		case ',':
			if !inStr && depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}
