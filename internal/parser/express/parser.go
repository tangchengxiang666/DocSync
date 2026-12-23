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
	reRouteCall    = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\.\s*(get|post|put|delete|patch|head|options)\s*\(\s*['"\x60]([^'"\x60]+)['"\x60]`)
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

	// Pass 1: discover app.use('/prefix', routerVar) mounts (both imported and same-file routers)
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

			ep := ir.Endpoint{
				Method:     method,
				Path:       fullPath,
				Summary:    extractPrecedingComment(lines, idx),
				SourceFile: f,
				Line:       idx + 1,
			}

			// Path parameters
			for _, pm := range reColonParam.FindAllStringSubmatch(rawPath, -1) {
				ep.Parameters = append(ep.Parameters, ir.Parameter{
					Name:     pm[1],
					In:       "path",
					Required: true,
					Schema:   &ir.Schema{Type: "string"},
				})
			}

			// Query parameters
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

			// Request body fields
			bodyFields := extractReqFields(bodyBlock, reBodyDot, reBodyDestr)
			if len(bodyFields) > 0 {
				props := map[string]*ir.Schema{}
				for _, bf := range bodyFields {
					props[bf] = &ir.Schema{Type: "string"}
				}
				ep.RequestBody = &ir.Schema{Type: "object", Properties: props}
			}

			ep.Responses = map[string]*ir.Schema{"200": extractExpressResponseSchema(bodyBlock)}
			endpoints = append(endpoints, ep)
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
