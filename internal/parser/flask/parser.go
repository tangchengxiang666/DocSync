package flask

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/mounts"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
	"github.com/tangchengxiang666/DocSync/internal/parser/pymounts"
)

var skipDirs = map[string]bool{
	".git": true, "__pycache__": true, ".venv": true, "venv": true, "site-packages": true, "node_modules": true,
}

var (
	reRouteDeco     = regexp.MustCompile(`^\s*@([A-Za-z_][A-Za-z0-9_]*)\.(route|get|post|put|delete|patch|head|options)\s*\(`)
	reAddURLRule    = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)\.add_url_rule\s*\(`)
	reMethodViewCls = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*MethodView[^)]*\)\s*:`)
	reTopDef        = regexp.MustCompile(`^def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	reClassHTTPDef  = regexp.MustCompile(`^\s+def\s+(get|post|put|delete|patch|head|options)\s*\(`)
	reAsViewAssign  = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*([A-Za-z_][A-Za-z0-9_]*)\.as_view\s*\(`)
	reAsViewInline  = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)\.as_view\s*\(`)
	reViewFuncKw    = regexp.MustCompile(`\bview_func\s*=\s*([A-Za-z_][A-Za-z0-9_.]*(?:\.as_view\s*\([^)]*\))?)`)
	reFirstStrArg   = regexp.MustCompile(`^\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*')\s*(?:,|$)`)
	reMethodsArg    = regexp.MustCompile(`\bmethods\s*=\s*[\[\({]([^\]\)}]*)[\]\)}]`)
	reStringLit     = regexp.MustCompile(`['"]([A-Za-z]+)['"]`)
	reFlaskParam    = regexp.MustCompile(`<(?:[A-Za-z_]\w*(?:\([^<>]*\))?:)?[A-Za-z_]\w*>`)
	reArgsGet       = regexp.MustCompile(`request\.args(?:\.get(?:list)?\s*\(\s*['"]([^'"]+)['"]|\[\s*['"]([^'"]+)['"]\s*\])`)
	reJSONGet       = regexp.MustCompile(`(?:request\.(?:get_json\(\)|json)|data)(?:\.get\s*\(\s*['"]([^'"]+)['"]|\[\s*['"]([^'"]+)['"]\s*\])`)
	reJsonifyCall   = regexp.MustCompile(`jsonify\s*\(([^)]+)\)`)
	reReturnDict    = regexp.MustCompile(`return\s+\{([^}]+)\}`)
	reDictKeyVal    = regexp.MustCompile(`['"]([A-Za-z_][A-Za-z0-9_]*)['"]\s*:`)
	reKwargKey      = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*=`)
	reDocstring     = regexp.MustCompile(`^\s*(?:"""|''')(.+?)(?:"""|''')?\s*$`)
)

// Parser parses Python Flask routes and Blueprints.
type Parser struct{}

func New() *Parser { return &Parser{} }

func (p *Parser) Name() string { return "flask" }

func (p *Parser) Parse(srcDir string) (*ir.Contract, error) {
	files, err := collectFiles(srcDir)
	if err != nil {
		return nil, err
	}
	return p.parseFiles(files, nil)
}

func (p *Parser) ParseChanged(srcDir string, changedFiles []string) (*ir.Contract, error) {
	files, err := collectFiles(srcDir)
	if err != nil {
		return nil, err
	}
	filter := pathnorm.MatchChangedFiles(srcDir, files, changedFiles)
	return p.parseFiles(files, filter)
}

func collectFiles(srcDir string) ([]string, error) {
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

func (p *Parser) parseFiles(files []string, filter map[string]bool) (*ir.Contract, error) {
	contents := make(map[string]string, len(files))

	funcBlocks := map[string]flaskBlock{}
	methodViews := map[string]*methodView{}
	asViewVars := map[string]string{}

	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := string(b)
		contents[f] = s
		scanFlaskSymbols(s, funcBlocks, methodViews, asViewVars)
	}

	graph := pymounts.Flask(files, contents)
	var endpoints []ir.Endpoint
	for _, f := range files {
		emit := func(owner, rawPath string, ep ir.Endpoint) {
			for _, prefix := range graph.Prefixes(mounts.Node{File: f, Name: owner}, filter) {
				path, params := convertFlaskPath(ir.JoinPaths(prefix, rawPath))
				mounted := ep
				mounted.Path = ir.NormalizeHTTPPath(path)
				mounted.Parameters = append(params, ep.Parameters...)
				endpoints = append(endpoints, mounted)
			}
		}
		lines := strings.Split(contents[f], "\n")
		for idx, line := range lines {
			if m := reRouteDeco.FindStringSubmatchIndex(line); m != nil {
				owner, deco := line[m[2]:m[3]], line[m[4]:m[5]]
				args, end, ok := collectBalancedCallArgs(lines, idx, m[1]-1)
				if !ok {
					continue
				}
				rawPath, restArgs, ok := routeLiteral(args)
				if !ok {
					continue
				}
				methods := extractFlaskMethods(deco, restArgs)
				bodyBlock, summary, handler := extractDefBlock(lines, end+1)

				queryParams := extractQueryParams(bodyBlock)
				bodyProps := extractBodyProps(bodyBlock)
				responses := responseSchemas(bodyBlock)

				for _, method := range methods {
					ep := ir.Endpoint{
						Method:     method,
						Summary:    summary,
						MethodName: handler,
						Parameters: queryParams,
						Responses:  responses,
						SourceFile: f,
						Line:       idx + 1,
					}
					if len(bodyProps) > 0 && (method == "POST" || method == "PUT" || method == "PATCH") {
						ep.RequestBody = &ir.Schema{Type: "object", Properties: bodyProps}
					}
					emit(owner, rawPath, ep)
				}
				continue
			}

			if am := reAddURLRule.FindStringSubmatchIndex(line); am != nil {
				owner := line[am[2]:am[3]]
				argStr, _, ok := collectBalancedCallArgs(lines, idx, am[1]-1)
				if !ok {
					continue
				}
				rawPath, rest, ok := routeLiteral(argStr)
				if !ok {
					continue
				}
				viewClass, viewFunc := resolveAddURLRuleTarget(argStr, asViewVars)
				explicitMethods := extractExplicitMethodsArg(rest)

				if viewClass != "" {
					mv := methodViews[viewClass]
					if mv == nil {
						continue
					}
					methodList := explicitMethods
					if methodList == nil {
						methodList = mv.methods
					}
					if methodList == nil {
						for mName := range mv.handlers {
							methodList = append(methodList, mName)
						}
						sort.Strings(methodList)
					}
					for _, method := range methodList {
						blk, implemented := mv.handlers[method]
						if !implemented {
							continue
						}
						queryParams := extractQueryParams(blk.body)
						bodyProps := extractBodyProps(blk.body)
						responses := responseSchemas(blk.body)
						ep := ir.Endpoint{
							Method:     method,
							Controller: viewClass, MethodName: strings.ToLower(method),
							Summary:    blk.summary,
							Parameters: queryParams,
							Responses:  responses,
							SourceFile: f,
							Line:       idx + 1,
						}
						if len(bodyProps) > 0 && (method == "POST" || method == "PUT" || method == "PATCH") {
							ep.RequestBody = &ir.Schema{Type: "object", Properties: bodyProps}
						}
						emit(owner, rawPath, ep)
					}
					continue
				}

				methods := explicitMethods
				if len(methods) == 0 {
					methods = []string{"GET"}
				}
				blk := funcBlocks[viewFunc]
				queryParams := extractQueryParams(blk.body)
				bodyProps := extractBodyProps(blk.body)
				responses := responseSchemas(blk.body)
				for _, method := range methods {
					ep := ir.Endpoint{
						Method:     method,
						MethodName: viewFunc,
						Summary:    blk.summary,
						Parameters: queryParams,
						Responses:  responses,
						SourceFile: f,
						Line:       idx + 1,
					}
					if len(bodyProps) > 0 && (method == "POST" || method == "PUT" || method == "PATCH") {
						ep.RequestBody = &ir.Schema{Type: "object", Properties: bodyProps}
					}
					emit(owner, rawPath, ep)
				}
			}
		}
	}

	sort.Slice(endpoints, func(i, j int) bool {
		if endpoints[i].Path != endpoints[j].Path {
			return endpoints[i].Path < endpoints[j].Path
		}
		return endpoints[i].Method < endpoints[j].Method
	})
	return &ir.Contract{Endpoints: endpoints}, nil
}

var routeEscapes = strings.NewReplacer(`\"`, `"`, `\'`, `'`, `\\`, `\`)

// Only an unescaped matching quote terminates the route. Converter
// arguments can contain commas, parentheses and either kind of quote.
func routeLiteral(args string) (string, string, bool) {
	match := reFirstStrArg.FindStringSubmatch(args)
	if match == nil {
		return "", "", false
	}
	v := match[1]
	path := routeEscapes.Replace(v[1 : len(v)-1])
	return path, args[len(match[0]):], true
}

func extractFlaskMethods(deco, restArgs string) []string {
	if deco != "route" {
		return []string{strings.ToUpper(deco)}
	}
	if methods := extractExplicitMethodsArg(restArgs); len(methods) > 0 {
		return methods
	}
	return []string{"GET"}
}

func convertFlaskPath(raw string) (string, []ir.Parameter) {
	var params []ir.Parameter
	oas := reFlaskParam.ReplaceAllStringFunc(raw, func(match string) string {
		inner := match[1 : len(match)-1]
		conv := ""
		name := inner
		if colon := strings.LastIndexByte(inner, ':'); colon > 0 {
			conv, _, _ = strings.Cut(strings.ToLower(inner[:colon]), "(")
			name = strings.TrimSpace(inner[colon+1:])
		}
		sch := &ir.Schema{Type: "string"}
		switch conv {
		case "int":
			sch = &ir.Schema{Type: "integer"}
		case "float":
			sch = &ir.Schema{Type: "number"}
		case "uuid":
			sch = &ir.Schema{Type: "string", Format: "uuid"}
		}
		params = append(params, ir.Parameter{
			Name:     name,
			In:       "path",
			Required: true,
			Schema:   sch,
		})
		return "{" + name + "}"
	})
	return oas, params
}

func extractDefBlock(lines []string, startIdx int) (string, string, string) {
	// Skip stacked decorators until def
	i := startIdx
	for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "@") {
		i++
	}
	if i >= len(lines) {
		return "", "", ""
	}
	defLine := lines[i]
	handler := ""
	if match := reTopDef.FindStringSubmatch(strings.TrimPrefix(strings.TrimSpace(defLine), "async ")); match != nil {
		handler = match[1]
	}
	baseIndent := len(defLine) - len(strings.TrimLeft(defLine, " \t"))
	var b strings.Builder
	summary := ""
	limit := i + 50
	if limit > len(lines) {
		limit = len(lines)
	}
	for j := i + 1; j < limit; j++ {
		trimmed := strings.TrimSpace(lines[j])
		if trimmed == "" {
			continue
		}
		indent := len(lines[j]) - len(strings.TrimLeft(lines[j], " \t"))
		if indent <= baseIndent {
			break
		}
		if summary == "" {
			if dm := reDocstring.FindStringSubmatch(lines[j]); dm != nil {
				summary = strings.TrimSpace(dm[1])
			}
		}
		b.WriteString(lines[j])
		b.WriteByte('\n')
	}
	return b.String(), summary, handler
}

func extractQueryParams(block string) []ir.Parameter {
	array := map[string]bool{}
	seen := map[string]bool{}
	var names []string
	for _, m := range reArgsGet.FindAllStringSubmatch(block, -1) {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		if strings.HasPrefix(m[0], "request.args.getlist") {
			array[name] = true
		}
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var out []ir.Parameter
	for _, n := range names {
		schema := &ir.Schema{Type: "string"}
		if array[n] {
			schema = &ir.Schema{Type: "array", Items: schema}
		}
		out = append(out, ir.Parameter{Name: n, In: "query", Schema: schema})
	}
	return out
}

func extractBodyProps(block string) map[string]*ir.Schema {
	props := map[string]*ir.Schema{}
	for _, m := range reJSONGet.FindAllStringSubmatch(block, -1) {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		if name != "" {
			props[name] = &ir.Schema{Type: "string"}
		}
	}
	return props
}

var returnLine = regexp.MustCompile(`(?m)^\s*return\b([^\n]*)`)
var tupleStatus = regexp.MustCompile(`^([1-5]\d\d)\s*(?:,|$|#)`)

// Only a top-level tuple's second element is the response code. A comma
// inside jsonify(), a dictionary or a string does not delimit the status.
func responseSchemas(block string) map[string]*ir.Schema {
	ep := ir.Endpoint{}
	schema := extractResponseSchema(block)
	for _, line := range returnLine.FindAllStringSubmatch(block, -1) {
		expr := strings.TrimSpace(line[1])
		if strings.HasPrefix(expr, "(") && pathnorm.ConstraintEnd(expr[1:], '(', ')') == len(expr)-2 {
			expr = expr[1 : len(expr)-1]
		}
		code := "200"
		var quote byte
		depth := 0
		for i := 0; i < len(expr); i++ {
			c := expr[i]
			if quote != 0 {
				if c == '\\' {
					i++
				} else if c == quote {
					quote = 0
				}
				continue
			}
			if c == '#' {
				break
			}
			if c == ',' && depth == 0 {
				if m := tupleStatus.FindStringSubmatch(strings.TrimSpace(expr[i+1:])); m != nil {
					code = m[1]
				}
				break
			}
			switch c {
			case '"', '\'':
				quote = c
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth--
			}
		}
		httpstatus.Set(&ep, code, schema)
	}
	if len(ep.Responses) == 0 {
		httpstatus.Set(&ep, "200", schema)
	}
	return ep.Responses
}

func extractResponseSchema(block string) *ir.Schema {
	props := map[string]*ir.Schema{}
	for _, m := range reJsonifyCall.FindAllStringSubmatch(block, -1) {
		inner := strings.TrimSpace(m[1])
		if strings.HasPrefix(inner, "{") {
			for _, km := range reDictKeyVal.FindAllStringSubmatch(inner, -1) {
				props[km[1]] = &ir.Schema{Type: "any"}
			}
		} else {
			for _, km := range reKwargKey.FindAllStringSubmatch(inner, -1) {
				props[km[1]] = &ir.Schema{Type: "any"}
			}
		}
	}
	if len(props) == 0 {
		for _, m := range reReturnDict.FindAllStringSubmatch(block, -1) {
			for _, km := range reDictKeyVal.FindAllStringSubmatch(m[1], -1) {
				props[km[1]] = &ir.Schema{Type: "any"}
			}
		}
	}
	if len(props) > 0 {
		return &ir.Schema{Type: "object", Properties: props}
	}
	// Fallback to opaque "any" so documented response fields are not falsely reported as removed.
	return &ir.Schema{Type: "any"}
}

type flaskBlock struct {
	body    string
	summary string
}

type methodView struct {
	handlers map[string]flaskBlock
	methods  []string
}

func scanFlaskSymbols(src string, funcBlocks map[string]flaskBlock, methodViews map[string]*methodView, asViewVars map[string]string) {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	curClass := ""
	classIndent, memberIndent := -1, -1
	for i, line := range lines {
		if m := reAsViewAssign.FindStringSubmatch(line); m != nil {
			asViewVars[m[1]] = m[2]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if curClass != "" && indent <= classIndent {
			curClass = ""
			classIndent = -1
		}
		if cm := reMethodViewCls.FindStringSubmatch(trimmed); cm != nil {
			curClass = cm[1]
			classIndent = indent
			memberIndent = -1
			methodViews[curClass] = &methodView{handlers: map[string]flaskBlock{}}
			continue
		}
		if curClass != "" {
			if memberIndent < 0 {
				memberIndent = indent
			}
			if indent != memberIndent {
				continue
			}
			if key, _, ok := strings.Cut(trimmed, "="); ok && strings.TrimSpace(key) == "methods" {
				decl := trimmed
				for j := i + 1; j < len(lines) && j <= i+15 && !reMethodsArg.MatchString(decl); j++ {
					decl += " " + strings.TrimSpace(lines[j])
				}
				methodViews[curClass].methods = extractExplicitMethodsArg(decl)
			}
			if dm := reClassHTTPDef.FindStringSubmatch(line); dm != nil {
				method := strings.ToUpper(dm[1])
				body, summary, _ := extractDefBlock(lines, i)
				methodViews[curClass].handlers[method] = flaskBlock{body: body, summary: summary}
			}
			continue
		}
		if indent == 0 {
			if fm := reTopDef.FindStringSubmatch(line); fm != nil {
				body, summary, _ := extractDefBlock(lines, i)
				funcBlocks[fm[1]] = flaskBlock{body: body, summary: summary}
			}
		}
	}
}

func collectBalancedCallArgs(lines []string, startLine, openParenCol int) (string, int, bool) {
	var buf strings.Builder
	buf.WriteString(lines[startLine][openParenCol:])
	for j := startLine; j < len(lines) && j <= startLine+15; j++ {
		if j > startLine {
			buf.WriteByte(' ')
			buf.WriteString(lines[j])
		}
		s := buf.String()
		depth := 0
		var quote byte
		for k := 0; k < len(s); k++ {
			ch := s[k]
			if quote != 0 {
				if ch == '\\' && k+1 < len(s) {
					k++
					continue
				}
				if ch == quote {
					quote = 0
				}
				continue
			}
			switch ch {
			case '\'', '"':
				quote = ch
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					return s[1:k], j, true
				}
			}
		}
	}
	return "", startLine, false
}

func resolveAddURLRuleTarget(argStr string, asViewVars map[string]string) (viewClass, viewFunc string) {
	if am := reAsViewInline.FindStringSubmatch(argStr); am != nil {
		return am[1], ""
	}
	if km := reViewFuncKw.FindStringSubmatch(argStr); km != nil {
		target := strings.TrimSpace(km[1])
		if cls, ok := asViewVars[target]; ok {
			return cls, ""
		}
		if dot := strings.LastIndexByte(target, '.'); dot >= 0 {
			target = target[dot+1:]
		}
		return "", target
	}
	// Positional form: add_url_rule("/health", "health", health, methods=["GET"])
	parts := splitTopLevelArgs(argStr)
	if len(parts) >= 3 {
		p := strings.TrimSpace(parts[2])
		if !strings.Contains(p, "=") {
			if cls, ok := asViewVars[p]; ok {
				return cls, ""
			}
			if dot := strings.LastIndexByte(p, '.'); dot >= 0 {
				p = p[dot+1:]
			}
			return "", p
		}
	}
	return "", ""
}

func splitTopLevelArgs(s string) []string {
	var out []string
	depth := 0
	var quote byte
	start := 0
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
		case '\'', '"':
			quote = ch
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func extractExplicitMethodsArg(argStr string) []string {
	if mm := reMethodsArg.FindStringSubmatch(argStr); mm != nil {
		out := []string{}
		for _, sm := range reStringLit.FindAllStringSubmatch(mm[1], -1) {
			out = append(out, strings.ToUpper(sm[1]))
		}
		return out
	}
	return nil
}
