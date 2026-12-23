package aspnet

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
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
	reActionName    = regexp.MustCompile(`\bpublic\s+[^(){};=\[\]]+?\s+([A-Za-z_]\w*)\s*\(`)
	reApiController = regexp.MustCompile(`\[ApiController\]`)
	reClassRoute    = regexp.MustCompile(`\[Route\s*\(\s*"([^"]+)"\s*\)\]`)
	reHttpVerb      = regexp.MustCompile(`\[(HttpGet|HttpPost|HttpPut|HttpDelete|HttpPatch)(?:\("([^"]*)"\))?\]`)
	reClassDecl     = regexp.MustCompile(`(?:public|internal)\s+(?:partial\s+)?class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reRecordDecl    = regexp.MustCompile(`(?:public|internal)\s+record\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reFromBody      = regexp.MustCompile(`\[FromBody\]\s*([A-Za-z_][A-Za-z0-9_]+)`)
	reFromQuery     = regexp.MustCompile(`\[FromQuery\]\s*([A-Za-z_][A-Za-z0-9_?<>\[\]]+)?\s*([A-Za-z_][A-Za-z0-9_]*)`)
	reFromRoute     = regexp.MustCompile(`\[FromRoute\]\s*([A-Za-z_][A-Za-z0-9_?<>\[\]]+)?\s*([A-Za-z_][A-Za-z0-9_]*)`)
	reActionResult  = regexp.MustCompile(`ActionResult\s*<\s*([A-Za-z_][A-Za-z0-9_?<>\[\]]+)\s*>`)
	reTaskResult    = regexp.MustCompile(`Task\s*<\s*([A-Za-z_][A-Za-z0-9_?<>\[\]]+)\s*>`)
	reValueTask     = regexp.MustCompile(`ValueTask\s*<\s*([A-Za-z_][A-Za-z0-9_?<>\[\]]+)\s*>`)
	reProp          = regexp.MustCompile(`(?:\[Required\]\s*)?(?:public\s+)?([A-Za-z_][A-Za-z0-9_?<>\[\]]+)\s+([A-Za-z_][A-Za-z0-9_]*)\s*\{\s*get`)
	reListType      = regexp.MustCompile(`(?:List|IEnumerable)<\s*([A-Za-z_][A-Za-z0-9_]+)\s*>`)
	rePathTemplate  = regexp.MustCompile(`\{([^:}]+)(?::([^}]+))?\}`)
	rePathParamNorm = regexp.MustCompile(`\{([^:}]+):[^}]+\}`)
	reSigTypedParam = regexp.MustCompile(`\b(int|long|short|byte|uint|ulong|float|double|decimal|bool)\??\s+([A-Za-z_][A-Za-z0-9_]*)\b`)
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
	for _, f := range files {
		b, _ := os.ReadFile(f)
		parseModels(string(b), models)
	}
	var routes []ir.Endpoint
	for _, f := range files {
		b, _ := os.ReadFile(f)
		text := string(b)
		if !reApiController.MatchString(text) && !strings.Contains(text, "ControllerBase") {
			continue
		}
		routes = append(routes, parseControllerFile(f, text, models)...)
	}
	return &ir.Contract{Endpoints: dedupe(filterByDirty(routes, dirty))}, nil
}

func parseModels(text string, models map[string]*ir.Schema) {
	lines := strings.Split(text, "\n")
	cur := ""
	pendingJSONName := ""
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if m := reClassDecl.FindStringSubmatch(trim); m != nil {
			cur = cleanType(m[1])
			pendingJSONName = ""
			models[cur] = &ir.Schema{Type: "object", Name: cur, Properties: map[string]*ir.Schema{}}
			for _, pm := range reProp.FindAllStringSubmatch(trim, -1) {
				models[cur].Properties[pm[2]] = csTypeSchema(pm[1])
			}
			continue
		}
		if m := reRecordDecl.FindStringSubmatch(trim); m != nil {
			cur = cleanType(m[1])
			pendingJSONName = ""
			models[cur] = &ir.Schema{Type: "object", Name: cur, Properties: map[string]*ir.Schema{}}
			parseRecordPrimaryCtor(lines, i, models[cur])
			for _, pm := range reProp.FindAllStringSubmatch(trim, -1) {
				models[cur].Properties[pm[2]] = csTypeSchema(pm[1])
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
				models[cur].Properties[propName] = csTypeSchema(pm[1])
			}
		}
	}
}

func parseControllerFile(file, text string, models map[string]*ir.Schema) []ir.Endpoint {
	lines := strings.Split(text, "\n")
	classRoute := ""
	controller := ""
	var routes []ir.Endpoint
	for i, line := range lines {
		ln := i + 1
		trim := strings.TrimSpace(line)
		if m := reClassRoute.FindStringSubmatch(trim); m != nil {
			classRoute = m[1]
		}
		if m := reClassDecl.FindStringSubmatch(trim); m != nil {
			controller = m[1]
		}
		if m := reHttpVerb.FindStringSubmatch(trim); m != nil {
			method := strings.ToUpper(strings.TrimPrefix(m[1], "Http"))
			sub := m[2]
			path := buildPath(classRoute, strings.TrimSuffix(controller, "Controller"), sub)
			ep := ir.Endpoint{Method: method, Path: path, Controller: controller, SourceFile: file, Line: ln}
			for _, p := range templatePathParams(sub) {
				ep.Parameters = append(ep.Parameters, p)
			}
			sigLine := joinMethodSignature(lines, i)
			if match := reActionName.FindStringSubmatch(sigLine); match != nil {
				ep.MethodName = match[1]
			}
			if bm := reFromBody.FindStringSubmatch(sigLine); bm != nil {
				ep.RequestBody = cloneSch(models[cleanType(bm[1])])
			}
			for _, qm := range reFromQuery.FindAllStringSubmatch(sigLine, -1) {
				name := qm[2]
				if name == "" && qm[1] != "" {
					name = paramName(qm[1])
				}
				if name == "" {
					continue
				}
				ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "query", Schema: csTypeSchema(qm[1])})
			}
			if rm := reFromRoute.FindStringSubmatch(sigLine); rm != nil {
				name := rm[2]
				if name == "" && rm[1] != "" {
					name = paramName(rm[1])
				}
				ep.Parameters = mergePathParam(ep.Parameters, name, csTypeSchema(rm[1]))
			}
			if lp := strings.LastIndexByte(sigLine, '('); lp >= 0 {
				if rp := strings.IndexByte(sigLine[lp:], ')'); rp > 0 {
					paramList := sigLine[lp+1 : lp+rp]
					for _, im := range reSigTypedParam.FindAllStringSubmatch(paramList, -1) {
						pType, pName := im[1], im[2]
						for idx := range ep.Parameters {
							if ep.Parameters[idx].In == "path" && strings.EqualFold(ep.Parameters[idx].Name, pName) {
								ep.Parameters[idx].Schema = csTypeSchema(pType)
								ep.Parameters[idx].Name = pName
							}
						}
					}
				}
			}
			if resp := responseSchema(sigLine, models); resp != nil {
				ep.Responses = map[string]*ir.Schema{"200": resp}
			}
			routes = append(routes, ep)
		}
	}
	return routes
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

func templatePathParams(tmpl string) []ir.Parameter {
	var out []ir.Parameter
	for _, m := range rePathTemplate.FindAllStringSubmatch(tmpl, -1) {
		typ := "string"
		switch strings.ToLower(strings.TrimSpace(m[2])) {
		case "int", "long", "short", "byte", "uint", "ulong":
			typ = "integer"
		case "float", "double", "decimal":
			typ = "number"
		case "bool":
			typ = "boolean"
		}
		out = append(out, ir.Parameter{
			Name: m[1], In: "path", Required: true, Schema: &ir.Schema{Type: typ},
		})
	}
	return out
}

func mergePathParam(params []ir.Parameter, name string, sch *ir.Schema) []ir.Parameter {
	for i := range params {
		if params[i].In == "path" && strings.EqualFold(params[i].Name, name) {
			params[i].Schema = sch
			params[i].Name = name
			return params
		}
	}
	return append(params, ir.Parameter{Name: name, In: "path", Required: true, Schema: sch})
}

func joinMethodSignature(lines []string, attrIdx int) string {
	var b strings.Builder
	for j := attrIdx; j < len(lines) && j <= attrIdx+2; j++ {
		line := strings.TrimSpace(lines[j])
		b.WriteString(line)
		b.WriteByte(' ')
		if j > attrIdx && strings.Contains(line, "{") {
			break
		}
		if strings.Contains(line, ";") {
			break
		}
	}
	return b.String()
}

func buildPath(classRoute, controller, methodTemplate string) string {
	cr := classRoute
	cr = strings.ReplaceAll(cr, "[controller]", controller)
	cr = strings.TrimSuffix(cr, "/")
	mt := methodTemplate
	mt = rePathParamNorm.ReplaceAllString(mt, "{$1}")
	if mt == "" {
		return "/" + strings.Trim(cr, "/")
	}
	if strings.HasPrefix(mt, "/") {
		return "/" + strings.Trim(strings.Trim(cr, "/")+"/"+strings.Trim(mt, "/"), "/")
	}
	return "/" + strings.Trim(cr+"/"+mt, "/")
}

func csTypeSchema(raw string) *ir.Schema {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return &ir.Schema{Type: "string"}
	}
	nullable := strings.HasSuffix(raw, "?")
	raw = strings.TrimSuffix(raw, "?")
	if m := reListType.FindStringSubmatch(raw); m != nil {
		return &ir.Schema{Type: "array", Items: csTypeSchema(m[1])}
	}
	switch raw {
	case "int", "long", "short", "byte", "uint", "ulong":
		return &ir.Schema{Type: "integer"}
	case "float", "double", "decimal":
		return &ir.Schema{Type: "number"}
	case "bool", "boolean":
		return &ir.Schema{Type: "boolean"}
	case "string", "String":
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

func paramName(t string) string {
	t = cleanType(t)
	if t == "" {
		return ""
	}
	if len(t) == 1 {
		return strings.ToLower(t)
	}
	return strings.ToLower(t[:1]) + t[1:]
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
func parseRecordPrimaryCtor(lines []string, startIdx int, model *ir.Schema) {
	var buf strings.Builder
	foundOpen := false
	depth := 0
	for j := startIdx; j < len(lines) && j <= startIdx+15; j++ {
		line := lines[j]
		for k := 0; k < len(line); k++ {
			ch := line[k]
			if !foundOpen {
				if ch == '(' {
					foundOpen = true
					depth = 1
				} else if ch == '{' || ch == ';' {
					return
				}
				continue
			}
			if ch == '(' {
				depth++
				buf.WriteByte(ch)
			} else if ch == ')' {
				depth--
				if depth == 0 {
					goto parseParams
				}
				buf.WriteByte(ch)
			} else {
				buf.WriteByte(ch)
			}
		}
		if foundOpen {
			buf.WriteByte(' ')
		}
	}
	return

parseParams:
	raw := strings.TrimSpace(buf.String())
	if raw == "" {
		return
	}
	for _, part := range splitTopLevelCommas(raw) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		jsonAlias := ""
		if jm := reJsonPropName.FindStringSubmatch(part); jm != nil {
			jsonAlias = jm[1]
		}
		// Strip leading C# attributes like [property: JsonPropertyName("...")] or [Required]
		for strings.HasPrefix(part, "[") {
			end := strings.IndexByte(part, ']')
			if end < 0 {
				break
			}
			part = strings.TrimSpace(part[end+1:])
		}
		hasDefault := false
		if eq := strings.IndexByte(part, '='); eq >= 0 {
			hasDefault = true
			part = strings.TrimSpace(part[:eq])
		}
		fields := strings.Fields(part)
		if len(fields) < 2 {
			continue
		}
		rawType := fields[len(fields)-2]
		propName := fields[len(fields)-1]
		if jsonAlias != "" {
			propName = jsonAlias
		}
		sch := csTypeSchema(rawType)
		if strings.HasSuffix(rawType, "?") {
			sch.Nullable = true
			sch.Required = false
		} else if !hasDefault {
			sch.Required = true
		}
		model.Properties[propName] = sch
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
