package express

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/mounts"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true, "build": true, "out": true, "coverage": true,
}

var (
	reNamedHandler = regexp.MustCompile(`(?:^|,)\s*(?:([a-zA-Z_$][\w$]*)\.)?([a-zA-Z_$][\w$]*)\s*$`)
	reRouteCall    = codePattern(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*(get|post|put|delete|patch|head|options|trace|all)\s*\(`)
	reChainRoute   = codePattern(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*route\s*\(`)
	reUseMount     = codePattern(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*use\s*\(`)
	reImportDef    = codePattern(`import\s+([A-Za-z_$][A-Za-z0-9_$]*)\s+from\s+['"]([^'"]+)['"]`)
	reRequireDef   = codePattern(`(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*require\s*\(\s*['"]([^'"]+)['"]\s*\)`)
	reQueryDot     = codePattern(`\breq\.query` + propertyRead)
	reDestructure  = codePattern(`\b(?:const|let|var)\s*\{`)
	reBodyDot      = codePattern(`\breq\.body` + propertyRead)
	reBinding      = regexp.MustCompile(`^\s*=\s*req\s*\.\s*(query|body)\b`)
	reResponse     = codePattern(`\bres\s*\.\s*(?:(?:status|sendStatus)\s*\(\s*([1-5]\d\d)\s*\)\s*(?:\.\s*(?:json|send|end)\s*\()?|(?:json|send|end)\s*\()`)
	reLineComment  = regexp.MustCompile(`^\s*//\s*(.+)$`)
)

// Parser parses Express.js / Express TypeScript routes.
type Parser struct{}

func New() *Parser { return &Parser{} }

func (p *Parser) Name() string { return "express" }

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
	if len(filter) == 0 {
		return &ir.Contract{}, nil
	}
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
		lower := strings.ToLower(fi.Name())
		if strings.HasSuffix(lower, ".d.ts") || strings.HasSuffix(lower, ".test.ts") ||
			strings.HasSuffix(lower, ".spec.ts") || strings.HasSuffix(lower, ".test.js") ||
			strings.HasSuffix(lower, ".spec.js") {
			return nil
		}
		switch filepath.Ext(lower) {
		case ".js", ".ts", ".mjs", ".cjs":
			files = append(files, filepath.Clean(path))
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

func (p *Parser) parseFiles(files []string, filter map[string]bool) (*ir.Contract, error) {
	fileContents := make(map[string]string, len(files))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		fileContents[f] = string(b)
	}

	graph := mounts.Graph{}
	local := map[mounts.Node]bool{}
	receiver := func(file, name string) mounts.Node {
		n := mounts.Node{File: file, Name: name}
		if local[n] {
			return n
		}
		return mounts.Node{File: file}
	}
	for _, f := range files {
		content := fileContents[f]
		imports := map[string]string{}
		for _, re := range []jsPattern{reImportDef, reRequireDef} {
			for _, m := range re.matches(content) {
				imports[m[1]] = m[2]
			}
		}
		// Identify local receivers before connecting edges, regardless of declaration order.
		uses := routerMounts(content)
		for _, m := range uses {
			if _, imported := imports[m.child]; !imported {
				local[mounts.Node{File: f, Name: m.child}] = true
			}
		}
		for _, m := range uses {
			child := mounts.Node{File: f, Name: m.child}
			if rel, imported := imports[m.child]; imported {
				resolved := resolveImportPath(filepath.Dir(f), rel, fileContents)
				if resolved == "" {
					continue
				}
				child = mounts.Node{File: resolved}
			}
			graph.Add(receiver(f, m.receiver), child, m.prefix)
		}
	}

	var endpoints []ir.Endpoint
	for _, f := range files {
		content := fileContents[f]
		lines := strings.Split(content, "\n")
		cache := map[mounts.Node][]string{}
		prefixes := func(recv string) []string {
			node := receiver(f, recv)
			if _, ok := cache[node]; !ok {
				cache[node] = graph.Prefixes(node, filter)
			}
			return cache[node]
		}
		last, lineIdx := 0, 0
		for _, loc := range reRouteCall.indices(content) {
			recv := content[loc[2]:loc[3]]
			if ignoreReceiver(recv) {
				continue
			}
			// A route registration needs a handler after the path. A single
			// argument is a getter, including req.get(header) and app.get(setting).
			paths, comma := routePaths(content, loc[1])
			if len(paths) == 0 || comma >= len(content) || content[comma] != ',' {
				continue
			}
			handler := skipJSWhitespaceAndComments(content, comma+1)
			if handler >= len(content) || content[handler] == ')' {
				continue
			}
			lineIdx += strings.Count(content[last:loc[0]], "\n")
			last = loc[0]
			end := scanJSList(content, handler, nil)
			if end < 0 {
				continue
			}
			method := strings.ToUpper(content[loc[4]:loc[5]])
			ep := buildExpressEndpoint(f, method, content[handler:end], lines, lineIdx)
			endpoints = appendRoutes(endpoints, ep, prefixes(recv), paths)
		}
		endpoints = append(endpoints, extractChainedRoutes(f, content, lines, prefixes)...)
	}
	endpoints = expandTemplates(endpoints)
	sort.Slice(endpoints, func(i, j int) bool {
		if endpoints[i].Path != endpoints[j].Path {
			return endpoints[i].Path < endpoints[j].Path
		}
		return endpoints[i].Method < endpoints[j].Method
	})
	return &ir.Contract{Endpoints: endpoints}, nil
}

func resolveImportPath(dir, rel string, known map[string]string) string {
	if !strings.HasPrefix(rel, ".") {
		return ""
	}
	base := filepath.Clean(filepath.Join(dir, rel))
	candidates := []string{
		base,
		base + ".ts", base + ".js", base + ".mjs", base + ".cjs",
		filepath.Join(base, "index.ts"), filepath.Join(base, "index.js"),
	}
	for _, c := range candidates {
		if _, ok := known[c]; ok {
			return c
		}
	}
	return ""
}

// Express 4 exposes anonymous wildcard segments by position. Give each
// one a stable OpenAPI name without colliding with a declared parameter.
func nameWildcards(path string) string {
	if !strings.Contains(path, "/*") {
		return path
	}
	parts := strings.Split(path, "/")
	n := 0
	for i, part := range parts {
		if part != "*" {
			continue
		}
		for {
			n++
			name := "splat"
			if n > 1 {
				name += strconv.Itoa(n)
			}
			if !strings.Contains(path, ":"+name) && !strings.Contains(path, "*"+name) {
				parts[i] = "*" + name
				break
			}
		}
	}
	return strings.Join(parts, "/")
}

// Expand after collecting direct and chained routes so explicit handlers
// always take precedence over optional segments omitted from another route.
func expandTemplates(routes []ir.Endpoint) []ir.Endpoint {
	var optional []ir.Endpoint
	seen := make(map[string]bool)
	for i, route := range routes {
		paths, patterns := pathnorm.JSTemplates(nameWildcards(route.Path))
		for j, path := range paths {
			ep := route
			ep.Path = path
			ep.Parameters = nil
			pathnorm.BindPathParams(&ep, patterns)
			ep.Parameters = append(ep.Parameters, route.Parameters...)
			if j == 0 {
				routes[i] = ep
				seen[ep.Method+" "+path] = true
			} else {
				optional = append(optional, ep)
			}
		}
	}
	for _, ep := range optional {
		key := ep.Method + " " + ep.Path
		if !seen[key] {
			routes = append(routes, ep)
			seen[key] = true
		}
	}
	return routes
}

func extractPrecedingComment(lines []string, idx int) string {
	if idx <= 0 {
		return ""
	}
	if m := reLineComment.FindStringSubmatch(lines[idx-1]); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func ignoreReceiver(name string) bool {
	switch strings.ToLower(name) {
	case "axios", "http", "https", "client", "console", "map":
		return true
	}
	return false
}

func requestReads(block string, reDot jsPattern) map[string]*ir.Schema {
	out := map[string]*ir.Schema{}
	for _, m := range reDot.matches(block) {
		name := cmp.Or(m[1], m[2])
		if name != "" {
			out[name] = &ir.Schema{Type: "string"}
		}
	}
	return out
}

func bindRequestFields(ep *ir.Endpoint, block string) {
	query, body := requestReads(block, reQueryDot), requestReads(block, reBodyDot)
	for _, loc := range reDestructure.indices(block) {
		var parts []string
		end := scanJSList(block, loc[1], func(part string) { parts = append(parts, part) })
		if end < 0 || block[end] != '}' {
			continue
		}
		binding := reBinding.FindStringSubmatch(block[end+1:])
		if binding == nil {
			continue
		}
		// A nested object has its own keys, not top-level request fields.
		tail := strings.TrimSpace(block[end+1+len(binding[0]):])
		if strings.HasPrefix(tail, ".") || strings.HasPrefix(tail, "[") || strings.HasPrefix(tail, "?.") {
			continue
		}
		dst := body
		if binding[1] == "query" {
			dst = query
		}
		for _, part := range parts {
			key, sep, value := jsProperty(part)
			if key == "" {
				continue
			}
			if binding[1] == "body" {
				bindBodyField(dst, key, sep, value, 0)
			} else {
				dst[key] = &ir.Schema{Type: "string"}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(query)) {
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "query", Schema: query[name]})
	}
	if len(body) > 0 {
		ep.RequestBody = &ir.Schema{Type: "object", Properties: body}
	}
}

// Destructuring binds the original JSON key, even when its local identifier
// is renamed. Reuse the same object when separate reads select sibling fields.
func bindBodyField(dst map[string]*ir.Schema, key, sep, value string, depth int) {
	if key == "" || depth > 48 {
		return
	}
	if dst[key] == nil {
		dst[key] = &ir.Schema{Type: "string"}
	}
	switch sep {
	case ":":
		value = value[skipJSWhitespaceAndComments(value, 0):]
		if strings.HasPrefix(value, "{") {
			if dst[key].Type != "object" {
				dst[key] = &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
			}
			scanJSList(value, 1, func(part string) {
				child, op, rhs := jsProperty(part)
				bindBodyField(dst[key].Properties, child, op, rhs, depth+1)
			})
			return
		}
		alias, rhs, ok := strings.Cut(value, "=")
		if !ok || !jsIdent.MatchString(strings.TrimSpace(alias)) {
			return
		}
		value = rhs
	case "=":
	default:
		return
	}
	if schema := jsLiteral(value, depth); schema.Type != "any" {
		if schema.Type == "object" && dst[key].Type == "object" {
			maps.Copy(dst[key].Properties, schema.Properties)
		} else {
			dst[key] = schema
		}
	}
}

// Keep punctuation inside string literals and nested calls out of field names.
var jsKey = regexp.MustCompile(`^([a-zA-Z_$][\w$]*|'[^'\\]*'|"[^"\\]*")\s*([:=]|$)`)
var jsNumber = regexp.MustCompile(`^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$`)
var jsIdent = regexp.MustCompile(`^[a-zA-Z_$][\w$]*$`)

func jsProperty(part string) (key, separator, value string) {
	part = part[skipJSWhitespaceAndComments(part, 0):]
	m := jsKey.FindStringSubmatch(part)
	if m == nil {
		return "", "", ""
	}
	return strings.Trim(m[1], `"'`), m[2], part[len(m[0]):]
}

// Only infer literal shapes. A variable, spread or function call does not
// establish a response type and must not cause spurious type changes.
func jsLiteral(raw string, depth int) *ir.Schema {
	s := strings.TrimSpace(raw[skipJSWhitespaceAndComments(raw, 0):])
	unknown := &ir.Schema{Type: "any"}
	if s == "" || depth > 48 {
		return unknown
	}
	switch s[0] {
	case '{':
		props := map[string]*ir.Schema{}
		end := scanJSList(s, 1, func(part string) {
			if key, _, value := jsProperty(part); key != "" {
				props[key] = jsLiteral(value, depth+1)
			}
		})
		if end == len(s)-1 && (len(props) > 0 || skipJSWhitespaceAndComments(s, 1) == end) {
			return &ir.Schema{Type: "object", Properties: props, RequiredFieldsUnknown: true}
		}
	case '[':
		var items *ir.Schema
		end := scanJSList(s, 1, func(part string) {
			if strings.TrimSpace(part) == "" {
				return
			}
			value := jsLiteral(part, depth+1)
			if items == nil {
				items = value
			} else if items.Type != value.Type {
				items = unknown
			}
		})
		if end == len(s)-1 {
			return &ir.Schema{Type: "array", Items: items}
		}
	case '"', '\'', '`':
		if len(s) > 1 && s[len(s)-1] == s[0] && strings.IndexByte(s[1:len(s)-1], s[0]) < 0 {
			return &ir.Schema{Type: "string"}
		}
	default:
		if s == "true" || s == "false" {
			return &ir.Schema{Type: "boolean"}
		}
		if jsNumber.MatchString(s) {
			if strings.ContainsAny(s, ".eE") {
				return &ir.Schema{Type: "number"}
			}
			return &ir.Schema{Type: "integer"}
		}
	}
	return unknown
}

const (
	jsText       = `//[^\n]*|(?s:/\*.*?\*/)|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\x60(?:\\.|[^\x60\\])*\x60`
	propertyRead = `(?:\.([A-Za-z_$][A-Za-z0-9_$]*)|\[\s*['"\x60]([^'"\x60$]+)['"\x60]\s*\])`
	headerKey    = `['"\x60]([!#$%&*+.^_|~0-9a-zA-Z-]+)['"\x60]`
)

// Match source expressions while consuming comments and strings as opaque
// tokens. The extra capture distinguishes skipped text from actual code.
type jsPattern struct{ re *regexp.Regexp }

func codePattern(pattern string) jsPattern {
	return jsPattern{regexp.MustCompile(jsText + "|(" + pattern + ")")}
}

func (p jsPattern) indices(src string) [][]int {
	var out [][]int
	for _, m := range p.re.FindAllStringSubmatchIndex(src, -1) {
		if m[2] >= 0 {
			out = append(out, m[2:])
		}
	}
	return out
}

func (p jsPattern) matches(src string) [][]string {
	var out [][]string
	for _, m := range p.re.FindAllStringSubmatch(src, -1) {
		if m[1] != "" {
			out = append(out, m[1:])
		}
	}
	return out
}

var headerRead = codePattern(`\breq\s*\.\s*(?:` +
	`(?:get|header)\s*\(\s*` + headerKey + `\s*,?\s*\)` +
	`|headers\s*\[\s*` + headerKey + `\s*\]` +
	`|headers\s*\.\s*([a-zA-Z_$][\w$]*))`)

func bindHeaders(ep *ir.Endpoint, block string) {
	seen := map[string]bool{}
	for _, m := range headerRead.matches(block) {
		name := cmp.Or(m[1], m[2], m[3])
		if name == "" || ir.IsReservedHeader(name) {
			continue
		}
		p := ir.Parameter{In: "header", Name: name, Schema: &ir.Schema{Type: "string"}}
		if !seen[p.Key()] {
			ep.Parameters = append(ep.Parameters, p)
			seen[p.Key()] = true
		}
	}
}

func buildExpressEndpoint(file, method, bodyBlock string, lines []string, lineIdx int) ir.Endpoint {
	ep := ir.Endpoint{
		Method:     method,
		Summary:    extractPrecedingComment(lines, lineIdx),
		SourceFile: file, Line: lineIdx + 1,
	}
	if match := reNamedHandler.FindStringSubmatch(bodyBlock); match != nil {
		ep.Controller, ep.MethodName = match[1], match[2]
	}
	bindRequestFields(&ep, bodyBlock)
	bindHeaders(&ep, bodyBlock)
	bindResponses(&ep, bodyBlock)
	return ep
}

func bindResponses(ep *ir.Endpoint, block string) {
	pending := ""
	for _, loc := range reResponse.indices(block) {
		code := cmp.Or(pending, "200")
		pending = ""
		if loc[2] >= 0 {
			code = block[loc[2]:loc[3]]
			// status() sets a code without sending a response. A separate
			// res.json(...) statement should use it, not invent another 200.
			if block[loc[1]-1] != '(' && !strings.Contains(block[loc[0]:loc[1]], "sendStatus") {
				pending = code
				continue
			}
		}
		var schema *ir.Schema
		if open := loc[1] - 1; block[open] == '(' {
			if end := findMatchingParen(block, open); end >= 0 && end > open+1 {
				schema = jsLiteral(block[open+1:end], 0)
			}
		}
		httpstatus.Set(ep, code, schema)
	}
	if pending != "" {
		httpstatus.Set(ep, pending, nil)
	}
	if len(ep.Responses) == 0 {
		httpstatus.Set(ep, "200", &ir.Schema{Type: "any"})
	}
}

var validExpressChainMethods = map[string]string{
	"get": "GET", "post": "POST", "put": "PUT", "delete": "DELETE",
	"patch": "PATCH", "head": "HEAD", "options": "OPTIONS", "trace": "TRACE", "all": "ALL",
}

func extractChainedRoutes(file, content string, lines []string, prefixes func(string) []string) []ir.Endpoint {
	var out []ir.Endpoint
	matches := reChainRoute.indices(content)
	for _, loc := range matches {
		recv := content[loc[2]:loc[3]]
		if ignoreReceiver(recv) {
			continue
		}
		paths, pos := routePaths(content, loc[1])
		if len(paths) == 0 || pos >= len(content) || content[pos] != ')' {
			continue
		}
		pos++
		for pos < len(content) {
			pos = skipJSWhitespaceAndComments(content, pos)
			if pos >= len(content) || content[pos] != '.' {
				break
			}
			pos++ // skip '.'
			pos = skipJSWhitespaceAndComments(content, pos)
			mStart := pos
			for pos < len(content) && ((content[pos] >= 'a' && content[pos] <= 'z') || (content[pos] >= 'A' && content[pos] <= 'Z')) {
				pos++
			}
			methodWord := strings.ToLower(content[mStart:pos])
			pos = skipJSWhitespaceAndComments(content, pos)
			if pos >= len(content) || content[pos] != '(' {
				break
			}
			argEnd := findMatchingParen(content, pos)
			if argEnd < 0 {
				break
			}
			if httpMethod, ok := validExpressChainMethods[methodWord]; ok {
				bodyBlock := content[pos+1 : argEnd]
				lineIdx := strings.Count(content[:mStart], "\n")
				ep := buildExpressEndpoint(file, httpMethod, bodyBlock, lines, lineIdx)
				out = appendRoutes(out, ep, prefixes(recv), paths)
			}
			pos = argEnd + 1
		}
	}
	return out
}

func skipJSWhitespaceAndComments(s string, pos int) int {
	for pos < len(s) {
		switch {
		case s[pos] == ' ' || s[pos] == '\t' || s[pos] == '\r' || s[pos] == '\n':
			pos++
		case pos+1 < len(s) && s[pos] == '/' && s[pos+1] == '/':
			nl := strings.IndexByte(s[pos:], '\n')
			if nl < 0 {
				return len(s)
			}
			pos += nl + 1
		case pos+1 < len(s) && s[pos] == '/' && s[pos+1] == '*':
			end := strings.Index(s[pos+2:], "*/")
			if end < 0 {
				return len(s)
			}
			pos += end + 4
		default:
			return pos
		}
	}
	return pos
}

type routerMount struct{ receiver, prefix, child string }

func routerMounts(src string) []routerMount {
	var out []routerMount
	for _, m := range reUseMount.indices(src) {
		parent := src[m[2]:m[3]]
		paths, comma := routePaths(src, m[1])
		if len(paths) == 0 || comma >= len(src) || src[comma] != ',' {
			continue
		}
		// Scan the arguments after the literal mount prefix. Ignore inline
		// middleware, including identifiers inside nested calls and callbacks.
		var collect func(string)
		collect = func(arg string) {
			arg = strings.TrimSpace(arg[skipJSWhitespaceAndComments(arg, 0):])
			if strings.HasPrefix(arg, "[") && strings.HasSuffix(arg, "]") {
				scanJSList(arg, 1, collect)
			} else if jsIdent.MatchString(arg) {
				for _, prefix := range paths {
					out = append(out, routerMount{parent, prefix, arg})
				}
			}
		}
		start := len(out)
		if scanJSList(src, comma+1, collect) < 0 {
			out = out[:start]
		}
	}
	return out
}

func findMatchingParen(s string, openPos int) int {
	return scanJSList(s, openPos+1, nil)
}

// scanJSList starts inside a call or array and visits top-level arguments.
func scanJSList(s string, start int, visit func(string)) int {
	depth := 0
	var quote byte
	for i := start; i < len(s); i++ {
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
		if ch == '/' && i+1 < len(s) && (s[i+1] == '/' || s[i+1] == '*') {
			i = skipJSWhitespaceAndComments(s, i) - 1
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				if visit != nil {
					visit(s[start:i])
				}
				return i
			}
			depth--
		case ',':
			if depth == 0 && visit != nil {
				visit(s[start:i])
				start = i + 1
			}
		}
	}
	return -1
}
