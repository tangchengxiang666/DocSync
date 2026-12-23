package express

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
	".git": true, "node_modules": true, "dist": true, "build": true, "out": true, "coverage": true,
}

var (
	reNamedHandler = regexp.MustCompile(`(?:^|,)\s*(?:([a-zA-Z_$][\w$]*)\.)?([a-zA-Z_$][\w$]*)\s*$`)
	reRouteCall    = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*(get|post|put|delete|patch|head|options|all)\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]`)
	reChainRoute   = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*route\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]\s*\)`)
	reUseMount     = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*use\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]\s*,\s*([A-Za-z_$][A-Za-z0-9_$]*)`)
	reImportDef    = regexp.MustCompile(`import\s+([A-Za-z_$][A-Za-z0-9_$]*)\s+from\s+['"]([^'"]+)['"]`)
	reRequireDef   = regexp.MustCompile(`(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*=\s*require\s*\(\s*['"]([^'"]+)['"]\s*\)`)
	reQueryDot     = regexp.MustCompile(`\breq\.query\.([A-Za-z_$][A-Za-z0-9_$]*)`)
	reQueryDestr   = regexp.MustCompile(`(?:const|let|var)\s*\{\s*([^}]+)\}\s*=\s*req\.query`)
	reBodyDot      = regexp.MustCompile(`\breq\.body\.([A-Za-z_$][A-Za-z0-9_$]*)`)
	reBodyDestr    = regexp.MustCompile(`(?:const|let|var)\s*\{\s*([^}]+)\}\s*=\s*req\.body`)
	reResJSONObj   = regexp.MustCompile(`\bres\.(?:status\([^)]*\)\.)?(?:json|send)\s*\(\s*\{([^}]+)\}\s*\)`)
	reColonParam   = regexp.MustCompile(`:([A-Za-z_][A-Za-z0-9_]*)`)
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
		for _, re := range []*regexp.Regexp{reImportDef, reRequireDef} {
			for _, m := range re.FindAllStringSubmatch(content, -1) {
				imports[m[1]] = m[2]
			}
		}
		// Identify local receivers before connecting edges, regardless of declaration order.
		uses := reUseMount.FindAllStringSubmatch(content, -1)
		for _, m := range uses {
			if _, imported := imports[m[3]]; !imported {
				local[mounts.Node{File: f, Name: m[3]}] = true
			}
		}
		for _, m := range uses {
			child := mounts.Node{File: f, Name: m[3]}
			if rel, imported := imports[m[3]]; imported {
				resolved := resolveImportPath(filepath.Dir(f), rel, fileContents)
				if resolved == "" {
					continue
				}
				child = mounts.Node{File: resolved}
			}
			graph.Add(receiver(f, m[1]), child, m[2])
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
		for _, loc := range reRouteCall.FindAllStringSubmatchIndex(content, -1) {
			recv := content[loc[2]:loc[3]]
			if ignoreReceiver(recv) {
				continue
			}
			lineIdx += strings.Count(content[last:loc[0]], "\n")
			last = loc[0]
			open := loc[0] + strings.IndexByte(content[loc[0]:loc[1]], '(')
			end := findMatchingParen(content, open)
			if end < 0 {
				continue
			}
			method := strings.ToUpper(content[loc[4]:loc[5]])
			rawPath := content[loc[6]:loc[7]]
			for _, prefix := range prefixes(recv) {
				full := ir.JoinPaths(prefix, rawPath)
				endpoints = append(endpoints, buildExpressEndpoint(f, method, full, content[loc[1]:end], lines, lineIdx))
			}
		}
		endpoints = append(endpoints, extractChainedRoutes(f, content, lines, prefixes)...)
	}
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

func convertExpressPath(p string) string {
	return reColonParam.ReplaceAllString(p, "{$1}")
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

func extractReqFields(block string, reDot, reDestr *regexp.Regexp) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range reDot.FindAllStringSubmatch(block, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	for _, m := range reDestr.FindAllStringSubmatch(block, -1) {
		for _, part := range strings.Split(m[1], ",") {
			p := strings.TrimSpace(part)
			if colon := strings.IndexByte(p, ':'); colon > 0 {
				p = strings.TrimSpace(p[:colon])
			}
			if eq := strings.IndexByte(p, '='); eq > 0 {
				p = strings.TrimSpace(p[:eq])
			}
			if p != "" && !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

func extractExpressResponseSchema(block string) *ir.Schema {
	props := map[string]*ir.Schema{}
	for _, m := range reResJSONObj.FindAllStringSubmatch(block, -1) {
		for _, part := range strings.Split(m[1], ",") {
			p := strings.TrimSpace(part)
			if p == "" || strings.HasPrefix(p, "...") {
				continue
			}
			if colon := strings.IndexByte(p, ':'); colon > 0 {
				k := strings.Trim(strings.TrimSpace(p[:colon]), `"'`)
				if isJSIdent(k) {
					props[k] = &ir.Schema{Type: "any"}
				}
			} else if isJSIdent(p) {
				// ES6 shorthand: res.json({ id, title })
				props[p] = &ir.Schema{Type: "any"}
			}
		}
	}
	if len(props) > 0 {
		return &ir.Schema{Type: "object", Properties: props}
	}
	// Fallback to opaque "any" so documented response fields are not falsely reported as removed.
	return &ir.Schema{Type: "any"}
}

func isJSIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 && !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || r == '$') {
			return false
		}
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '$') {
			return false
		}
	}
	return true
}

func buildExpressEndpoint(file, method, rawPath, bodyBlock string, lines []string, lineIdx int) ir.Endpoint {
	ep := ir.Endpoint{
		Method: method, Path: convertExpressPath(rawPath),
		Summary:    extractPrecedingComment(lines, lineIdx),
		SourceFile: file, Line: lineIdx + 1,
	}
	if match := reNamedHandler.FindStringSubmatch(bodyBlock); match != nil {
		ep.Controller, ep.MethodName = match[1], match[2]
	}
	seenPath := map[string]bool{}
	for _, name := range ir.PathParamNames(ep.Path) {
		if seenPath[name] {
			continue
		}
		seenPath[name] = true
		ep.Parameters = append(ep.Parameters, ir.Parameter{
			Name:     name,
			In:       "path",
			Required: true,
			Schema:   &ir.Schema{Type: "string"},
		})
	}
	seenQ := map[string]bool{}
	for _, qName := range extractReqFields(bodyBlock, reQueryDot, reQueryDestr) {
		if !seenQ[qName] {
			seenQ[qName] = true
			ep.Parameters = append(ep.Parameters, ir.Parameter{
				Name:     qName,
				In:       "query",
				Required: false,
				Schema:   &ir.Schema{Type: "string"},
			})
		}
	}
	bodyFields := extractReqFields(bodyBlock, reBodyDot, reBodyDestr)
	if len(bodyFields) > 0 {
		props := map[string]*ir.Schema{}
		for _, bf := range bodyFields {
			props[bf] = &ir.Schema{Type: "string"}
		}
		ep.RequestBody = &ir.Schema{Type: "object", Properties: props}
	}
	ep.Responses = map[string]*ir.Schema{"200": extractExpressResponseSchema(bodyBlock)}
	return ep
}

var validExpressChainMethods = map[string]string{
	"get": "GET", "post": "POST", "put": "PUT", "delete": "DELETE",
	"patch": "PATCH", "head": "HEAD", "options": "OPTIONS", "all": "ALL",
}

func extractChainedRoutes(file, content string, lines []string, prefixes func(string) []string) []ir.Endpoint {
	var out []ir.Endpoint
	matches := reChainRoute.FindAllStringSubmatchIndex(content, -1)
	for _, loc := range matches {
		recv := content[loc[2]:loc[3]]
		if ignoreReceiver(recv) {
			continue
		}
		rawPath := content[loc[4]:loc[5]]
		pos := loc[1]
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
				for _, prefix := range prefixes(recv) {
					out = append(out, buildExpressEndpoint(file, httpMethod, ir.JoinPaths(prefix, rawPath), bodyBlock, lines, lineIdx))
				}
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

func findMatchingParen(s string, openPos int) int {
	depth := 0
	var quote byte
	for i := openPos; i < len(s); i++ {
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
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
