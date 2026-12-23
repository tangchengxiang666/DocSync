package express

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true, "build": true, "out": true, "coverage": true,
}

var (
	reRouteCall    = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*(get|post|put|delete|patch|head|options|all)\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]`)
	reChainRoute   = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*route\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]\s*\)`)
	reUseMount     = regexp.MustCompile(`\b[A-Za-z_$][A-Za-z0-9_$]*\s*\.\s*use\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]\s*,\s*([A-Za-z_$][A-Za-z0-9_$]*)`)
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
	return p.parseFiles(srcDir, files, nil)
}

func (p *Parser) ParseChanged(srcDir string, changedFiles []string) (*ir.Contract, error) {
	files, err := collectFiles(srcDir)
	if err != nil {
		return nil, err
	}
	filter := map[string]bool{}
	for _, cf := range changedFiles {
		abs := cf
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(srcDir, cf)
		}
		filter[filepath.Clean(abs)] = true
	}
	return p.parseFiles(srcDir, files, filter)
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

func (p *Parser) parseFiles(srcDir string, files []string, filter map[string]bool) (*ir.Contract, error) {
	fileContents := make(map[string]string, len(files))
	filePrefix := map[string]string{}
	localVarPrefix := map[string]map[string]string{}

	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		fileContents[f] = string(b)
	}

	// Pass 1: discover app.use('/prefix', routerVar) mounts (2 passes for nested router mounts)
	for pass := 0; pass < 2; pass++ {
		for _, f := range files {
			content := fileContents[f]
			imports := map[string]string{}
			for _, m := range reImportDef.FindAllStringSubmatch(content, -1) {
				imports[m[1]] = m[2]
			}
			for _, m := range reRequireDef.FindAllStringSubmatch(content, -1) {
				imports[m[1]] = m[2]
			}
			dir := filepath.Dir(f)
			for _, m := range reUseMount.FindAllStringSubmatch(content, -1) {
				prefix := m[1]
				varName := m[2]
				if rel, ok := imports[varName]; ok {
					if resolved := resolveImportPath(dir, rel, fileContents); resolved != "" {
						filePrefix[resolved] = ir.JoinPaths(filePrefix[f], prefix)
					}
				} else {
					if localVarPrefix[f] == nil {
						localVarPrefix[f] = map[string]string{}
					}
					localVarPrefix[f][varName] = prefix
				}
			}
		}
	}

	// Pass 2: extract routes from each file
	var endpoints []ir.Endpoint
	for _, f := range files {
		if filter != nil && !filter[f] {
			continue
		}
		content := fileContents[f]
		prefix := filePrefix[f]
		lines := strings.Split(content, "\n")
		for idx, line := range lines {
			m := reRouteCall.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			rawRecv := m[1]
			recv := strings.ToLower(rawRecv)
			// Ignore obvious non-router HTTP clients like axios.get / http.get / fetch
			if recv == "axios" || recv == "http" || recv == "https" || recv == "client" || recv == "console" || recv == "map" {
				continue
			}
			method := strings.ToUpper(m[2])
			rawPath := m[3]
			routePrefix := prefix
			if lp := localVarPrefix[f][rawRecv]; lp != "" {
				routePrefix = ir.JoinPaths(routePrefix, lp)
			}
			fullPath := ir.NormalizeHTTPPath(ir.JoinPaths(routePrefix, convertExpressPath(rawPath)))
			bodyBlock := extractHandlerBlock(lines, idx)
			endpoints = append(endpoints, buildExpressEndpoint(f, method, rawPath, fullPath, bodyBlock, lines, idx))
		}

		// Also extract chained routes: app.route('/items').get(...).post(...)
		endpoints = append(endpoints, extractChainedRoutes(f, content, lines, prefix, localVarPrefix[f])...)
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

func extractHandlerBlock(lines []string, startIdx int) string {
	var b strings.Builder
	depth := 0
	started := false
	limit := startIdx + 40
	if limit > len(lines) {
		limit = len(lines)
	}
	for i := startIdx; i < limit; i++ {
		line := lines[i]
		b.WriteString(line)
		b.WriteByte('\n')
		for _, ch := range line {
			switch ch {
			case '{':
				depth++
				started = true
			case '}':
				depth--
			}
		}
		if started && depth <= 0 {
			break
		}
	}
	return b.String()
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

func buildExpressEndpoint(file, method, rawPath, fullPath, bodyBlock string, lines []string, lineIdx int) ir.Endpoint {
	ep := ir.Endpoint{
		Method:     method,
		Path:       fullPath,
		Summary:    extractPrecedingComment(lines, lineIdx),
		SourceFile: file,
		Line:       lineIdx + 1,
	}
	for _, pm := range reColonParam.FindAllStringSubmatch(rawPath, -1) {
		ep.Parameters = append(ep.Parameters, ir.Parameter{
			Name:     pm[1],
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

func extractChainedRoutes(file, content string, lines []string, filePfx string, localVars map[string]string) []ir.Endpoint {
	var out []ir.Endpoint
	matches := reChainRoute.FindAllStringSubmatchIndex(content, -1)
	for _, loc := range matches {
		rawRecv := content[loc[2]:loc[3]]
		recv := strings.ToLower(rawRecv)
		if recv == "axios" || recv == "http" || recv == "https" || recv == "client" || recv == "console" || recv == "map" {
			continue
		}
		rawPath := content[loc[4]:loc[5]]
		routePrefix := filePfx
		if lp := localVars[rawRecv]; lp != "" {
			routePrefix = ir.JoinPaths(routePrefix, lp)
		}
		fullPath := ir.NormalizeHTTPPath(ir.JoinPaths(routePrefix, convertExpressPath(rawPath)))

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
				out = append(out, buildExpressEndpoint(file, httpMethod, rawPath, fullPath, bodyBlock, lines, lineIdx))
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
		if ch == '/' && i+1 < len(s) && s[i+1] == '/' {
			nl := strings.IndexByte(s[i:], '\n')
			if nl < 0 {
				return -1
			}
			i += nl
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

