package flask

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

var skipDirs = map[string]bool{
	".git": true, "__pycache__": true, ".venv": true, "venv": true, "site-packages": true, "node_modules": true,
}

var (
	reBlueprint     = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)\s*=\s*Blueprint\s*\(([^)]*)\)`)
	reURLPrefix     = regexp.MustCompile(`url_prefix\s*=\s*['"]([^'"]+)['"]`)
	reRegBlueprint  = regexp.MustCompile(`register_blueprint\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)([^)]*)\)`)
	reRouteDeco     = regexp.MustCompile(`^\s*@([A-Za-z_][A-Za-z0-9_]*)\.(route|get|post|put|delete|patch|head|options)\s*\(\s*['"]([^'"]*)['"]([^)]*)\)`)
	reMethodsArg    = regexp.MustCompile(`methods\s*=\s*[\[\(]([^\]\)]+)[\]\)]`)
	reStringLit     = regexp.MustCompile(`['"]([A-Za-z]+)['"]`)
	reFlaskParam    = regexp.MustCompile(`<((?:[A-Za-z_]+:)?[A-Za-z_][A-Za-z0-9_]*)>`)
	reArgsGet       = regexp.MustCompile(`request\.args(?:\.get\s*\(\s*['"]([^'"]+)['"]|\[\s*['"]([^'"]+)['"]\s*\])`)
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
	filter := map[string]bool{}
	for _, cf := range changedFiles {
		abs := cf
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(srcDir, cf)
		}
		filter[filepath.Clean(abs)] = true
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
	bpPrefixes := map[string]string{}

	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		s := string(b)
		contents[f] = s
		for _, m := range reBlueprint.FindAllStringSubmatch(s, -1) {
			if pm := reURLPrefix.FindStringSubmatch(m[2]); pm != nil {
				bpPrefixes[m[1]] = pm[1]
			}
		}
		for _, m := range reRegBlueprint.FindAllStringSubmatch(s, -1) {
			if pm := reURLPrefix.FindStringSubmatch(m[2]); pm != nil {
				bpPrefixes[m[1]] = ir.JoinPaths(pm[1], bpPrefixes[m[1]])
			}
		}
	}

	var endpoints []ir.Endpoint
	for _, f := range files {
		if filter != nil && !filter[f] {
			continue
		}
		lines := strings.Split(contents[f], "\n")
		for idx, line := range lines {
			m := reRouteDeco.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			owner := m[1]
			deco := strings.ToLower(m[2])
			rawPath := m[3]
			restArgs := m[4]

			methods := extractFlaskMethods(deco, restArgs)
			prefix := bpPrefixes[owner]
			oasPath, pathParams := convertFlaskPath(ir.JoinPaths(prefix, rawPath))
			bodyBlock, summary := extractDefBlock(lines, idx+1)

			queryParams := extractQueryParams(bodyBlock)
			bodyProps := extractBodyProps(bodyBlock)
			respSchema := extractResponseSchema(bodyBlock)

			for _, method := range methods {
				ep := ir.Endpoint{
					Method:     method,
					Path:       ir.NormalizeHTTPPath(oasPath),
					Summary:    summary,
					Parameters: append(append([]ir.Parameter(nil), pathParams...), queryParams...),
					Responses:  map[string]*ir.Schema{"200": respSchema},
					SourceFile: f,
					Line:       idx + 1,
				}
				if len(bodyProps) > 0 && (method == "POST" || method == "PUT" || method == "PATCH") {
					ep.RequestBody = &ir.Schema{Type: "object", Properties: bodyProps}
				}
				endpoints = append(endpoints, ep)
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

func extractFlaskMethods(deco, restArgs string) []string {
	if deco != "route" {
		return []string{strings.ToUpper(deco)}
	}
	if mm := reMethodsArg.FindStringSubmatch(restArgs); mm != nil {
		var out []string
		for _, sm := range reStringLit.FindAllStringSubmatch(mm[1], -1) {
			out = append(out, strings.ToUpper(sm[1]))
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{"GET"}
}

func convertFlaskPath(raw string) (string, []ir.Parameter) {
	var params []ir.Parameter
	oas := reFlaskParam.ReplaceAllStringFunc(raw, func(match string) string {
		inner := match[1 : len(match)-1]
		conv := ""
		name := inner
		if colon := strings.IndexByte(inner, ':'); colon > 0 {
			conv = strings.ToLower(strings.TrimSpace(inner[:colon]))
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

func extractDefBlock(lines []string, startIdx int) (string, string) {
	// Skip stacked decorators until def
	i := startIdx
	for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "@") {
		i++
	}
	if i >= len(lines) {
		return "", ""
	}
	defLine := lines[i]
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
	return b.String(), summary
}

func extractQueryParams(block string) []ir.Parameter {
	seen := map[string]bool{}
	var names []string
	for _, m := range reArgsGet.FindAllStringSubmatch(block, -1) {
		name := m[1]
		if name == "" {
			name = m[2]
		}
		if name != "" && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var out []ir.Parameter
	for _, n := range names {
		out = append(out, ir.Parameter{Name: n, In: "query", Schema: &ir.Schema{Type: "string"}})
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
