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
	reActionResult  = regexp.MustCompile(`ActionResult\s*<\s*([A-Za-z_][A-Za-z0-9_?<>\[\]]+)\s*>`)
	reTaskResult    = regexp.MustCompile(`Task\s*<\s*([A-Za-z_][A-Za-z0-9_?<>\[\]]+)\s*>`)
	reValueTask     = regexp.MustCompile(`ValueTask\s*<\s*([A-Za-z_][A-Za-z0-9_?<>\[\]]+)\s*>`)
	reProp          = regexp.MustCompile(`(?:\[Required\]\s*)?(?:public\s+)?([A-Za-z_][A-Za-z0-9_?<>\[\]]+)\s+([A-Za-z_][A-Za-z0-9_]*)\s*\{\s*get`)
	reListType      = regexp.MustCompile(`(?:List|IEnumerable)<\s*([A-Za-z_][A-Za-z0-9_]+)\s*>`)
	reJsonPropName  = regexp.MustCompile(`\[(?:JsonPropertyName|JsonProperty)\s*\(\s*"([^"]+)"\s*\)\]`)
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
	// JSON aliases and query binding names are independent in ASP.NET Core.
	queries.collectProperties(text)
	lines := strings.Split(text, "\n")
	cur := ""
	pendingJSONName := ""
	var pendingConverter string
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if m := reClassDecl.FindStringSubmatch(trim); m != nil {
			cur = cleanType(m[1])
			pendingJSONName = ""
			models[cur] = &ir.Schema{Type: "object", Name: cur, Properties: map[string]*ir.Schema{}}
			for _, pm := range reProp.FindAllStringSubmatch(trim, -1) {
				models[cur].Properties[pm[2]] = queries.wireType(pm[1], true, trim)
			}
			continue
		}
		if m := reRecordDecl.FindStringSubmatch(trim); m != nil {
			cur = cleanType(m[1])
			pendingJSONName = ""
			models[cur] = &ir.Schema{Type: "object", Name: cur, Properties: map[string]*ir.Schema{}}
			parseRecordPrimaryCtor(lines, i, models[cur], queries)
			for _, pm := range reProp.FindAllStringSubmatch(trim, -1) {
				models[cur].Properties[pm[2]] = queries.wireType(pm[1], true, trim)
			}
			continue
		}
		if cur != "" {
			inlineJSONName := ""
			if jm := reJsonPropName.FindStringSubmatch(trim); jm != nil {
				inlineJSONName = jm[1]
			}
			pms := reProp.FindAllStringSubmatch(trim, -1)
			if len(pms) == 0 {
				if enumConverter.MatchString(trim) {
					pendingConverter = trim
				}
				if inlineJSONName != "" {
					pendingJSONName = inlineJSONName
				}
				continue
			}
			for idx, pm := range pms {
				propName := pm[2]
				if idx == 0 {
					if inlineJSONName != "" {
						propName = inlineJSONName
					} else if pendingJSONName != "" {
						propName = pendingJSONName
					}
					pendingJSONName = ""
				}
				models[cur].Properties[propName] = queries.wireType(pm[1], true, pendingConverter+trim)
				pendingConverter = ""
			}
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
			resp := responseSchema(sigLine, models)
			queries.resolveEnums(resp, true, "")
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

func responseSchema(sig string, models map[string]*ir.Schema) *ir.Schema {
	for _, re := range []*regexp.Regexp{reActionResult, reTaskResult, reValueTask} {
		if m := re.FindStringSubmatch(sig); m != nil {
			return typeToSchema(unwrapTypeGenerics(m[1]), models)
		}
	}
	return nil
}

func typeToSchema(name string, models map[string]*ir.Schema) *ir.Schema {
	if m := reListType.FindStringSubmatch(name); m != nil {
		return &ir.Schema{Type: "array", Items: typeToSchema(m[1], models)}
	}
	if sch := models[name]; sch != nil {
		return cloneSch(sch)
	}
	return csTypeSchema(name)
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
	if m := reListType.FindStringSubmatch(raw); m != nil {
		return &ir.Schema{Type: "array", Items: csTypeSchema(m[1]), Nullable: nullable}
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
	if i := strings.LastIndex(t, "."); i >= 0 {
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

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// parseRecordPrimaryCtor extracts positional record parameters, e.g.:
// public record CreateProductDto(string Name, decimal Price, string? Description);
func parseRecordPrimaryCtor(lines []string, startIdx int, model *ir.Schema, queries *bindingIndex) {
	decl := strings.Join(lines[startIdx:min(startIdx+16, len(lines))], " ")
	open := strings.IndexAny(decl, "({;")
	if open < 0 || decl[open] != '(' {
		return
	}
	raw, ok := parameterList(decl[open:])
	if !ok {
		return
	}
	for _, part := range splitTopLevelCommas(raw) {
		attrs, typ, name, hasDefault := parameterParts(part)
		if name == "" {
			continue
		}
		queries.add(model.Name, attrs, typ, name)
		if jm := reJsonPropName.FindStringSubmatch(attrs); jm != nil {
			name = jm[1]
		}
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
