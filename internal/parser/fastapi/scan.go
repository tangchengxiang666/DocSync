package fastapi

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/parser/pymounts"
	"github.com/tangchengxiang666/DocSync/internal/parser/source"
)

type pyFile struct {
	path string
	src  string
}

func collectPyFiles(srcDir string) ([]pyFile, error) {
	var files []pyFile
	err := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			if info != nil && skipPyDir(info.Name()) {
				return filepath.SkipDir
			}
			return err
		}
		if !strings.HasSuffix(path, ".py") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		files = append(files, pyFile{path: pathnormFile(path), src: source.Python(string(data))})
		return nil
	})
	return files, err
}

func pathnormFile(path string) string {
	p, _ := filepath.Abs(path)
	return strings.ReplaceAll(p, "\\", "/")
}

func parseAllClasses(src, file string, raw map[string]*pyClass) {
	imports := pymounts.ParseImports(src)
	for _, m := range classRe.FindAllStringSubmatchIndex(src, -1) {
		name := src[m[2]:m[3]]
		basesRaw := src[m[4]:m[5]]
		pc := &pyClass{name: name, file: file}
		for _, b := range strings.Split(basesRaw, ",") {
			b = strings.TrimSpace(strings.Split(b, "[")[0])
			if b != "" {
				pc.bases = append(pc.bases, b)
			}
		}
		body := extractIndentedBlock(src, m[1])
		pc.generator = readGenerator(body, basesRaw, imports)
		pc.fields = parseFields(body)
		raw[name] = pc
	}
}

func resolveModelClasses(raw map[string]*pyClass) map[string]*pyClass {
	isModel := map[string]bool{}
	for name, pc := range raw {
		if isDirectModel(pc.bases) {
			isModel[name] = true
		}
	}
	for {
		changed := false
		for name, pc := range raw {
			if isModel[name] {
				continue
			}
			for _, b := range pc.bases {
				if isModel[b] {
					isModel[name] = true
					changed = true
					break
				}
			}
		}
		if !changed {
			break
		}
	}
	out := map[string]*pyClass{}
	for name, pc := range raw {
		if isModel[name] {
			out[name] = pc
		}
	}
	return out
}

func isDirectModel(bases []string) bool {
	for _, b := range bases {
		if b == "BaseModel" || strings.Contains(b, "BaseModel") {
			return true
		}
	}
	return false
}

var decoStart = regexp.MustCompile(`(?m)^[ \t]*@(\w+)\.(get|post|put|delete|patch|head|options|trace|api_route)\s*\(`)
var decoratedDef = regexp.MustCompile(`(?m)^[ \t]*(?:async[ \t]+)?(def[ \t]+\w+[ \t]*\()`)

var statusLiteral = regexp.MustCompile(`^(?:(?:\w+\.)*HTTP_)?([1-5][0-9]{2})(?:_[A-Z][A-Z0-9_]*)?$`)

func parseRoutesAdvanced(src, file string) []routeInfo {
	var out []routeInfo
	src = strings.ReplaceAll(src, "\r\n", "\n")
	// Each decorator registers a route. Several decorators may share the
	// same handler, so consuming its signature must not skip its siblings.
	for _, loc := range decoStart.FindAllStringSubmatchIndex(src, -1) {
		start := loc[0]
		routerVar := src[loc[2]:loc[3]]
		method := strings.ToUpper(src[loc[4]:loc[5]])
		decoText, end := readBalanced(src, loc[1]-1)
		def := decoratedDef.FindStringSubmatchIndex(src[end:])
		if def == nil || !strings.HasSuffix(decoText, ")") {
			continue
		}
		sigStart, popen := end+def[2], end+def[3]-1
		sigLine := strings.Count(src[:sigStart], "\n") + 1
		_, sigEnd := readBalanced(src, popen)
		if sigEnd <= sigStart {
			continue
		}
		sig := src[sigStart:sigEnd]
		if tail := strings.TrimLeft(src[sigEnd:], " \t"); strings.HasPrefix(tail, "->") {
			if j := strings.Index(tail, ":"); j > 0 {
				sig += tail[:j]
			}
		}
		r := routeInfo{
			method: method, routerVar: routerVar, file: file,
			handler: strings.TrimSpace(src[sigStart+3 : popen]),
			line:    strings.Count(src[:start], "\n") + 1, funcLine: sigLine,
		}
		args := decoText[1 : len(decoText)-1]
		r.responseModel = keywordValue(args, "response_model")
		if m := statusLiteral.FindStringSubmatch(keywordValue(args, "status_code")); m != nil {
			r.statusCode = m[1]
		}
		deps := keywordValue(args, "dependencies")
		if strings.HasPrefix(deps, "[") && strings.HasSuffix(deps, "]") {
			r.dependencies = splitParamsAware(deps[1 : len(deps)-1])
		}
		path, ok := routePath(args)
		if !ok {
			continue
		}
		r.path = path
		if r.responseModel == "" {
			if rt := extractReturnType(sig); rt != "" {
				r.responseModel = rt
			}
		}
		if i := strings.Index(sig, "("); i >= 0 {
			if j := lastCloseParen(sig, i); j > i {
				r.params = splitParamsAware(sig[i+1 : j])
			}
		}
		for _, verb := range routeMethods(method, args) {
			r.method = verb
			out = append(out, r)
		}
	}
	return out
}

func readBalanced(src string, open int) (string, int) {
	if open >= len(src) || src[open] != '(' {
		return "", open
	}
	depth, quote := 0, byte(0)
	for i := open; i < len(src); i++ {
		ch := src[i]
		if quote != 0 {
			if ch == quote && (i == 0 || src[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return src[open : i+1], i + 1
			}
		}
	}
	return src[open:], len(src)
}

func lastCloseParen(s string, from int) int {
	depth := 0
	quote := byte(0)
	for i := from; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func routePath(args string) (string, bool) {
	for i, arg := range splitParamsAware(args) {
		key, value, named := cutTopLevel(arg, '=')
		if !named && i == 0 {
			value = arg
		} else if !named || strings.TrimSpace(key) != "path" {
			continue
		}
		value = strings.TrimSpace(value)
		path := quotedLiteral(value)
		return path, path != "" || value == `""` || value == `''`
	}
	return "", false
}

func routeMethods(method, args string) []string {
	if method != "API_ROUTE" {
		return []string{method}
	}
	raw := keywordValue(args, "methods")
	if raw == "" || raw == "None" {
		return []string{"GET"}
	}
	if len(raw) < 2 || !strings.ContainsAny(raw[:1], "[({") {
		return nil
	}
	var methods []string
	for _, part := range splitParamsAware(raw[1 : len(raw)-1]) {
		switch verb := strings.ToUpper(quotedLiteral(part)); verb {
		case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS", "TRACE":
			methods = append(methods, verb)
		}
	}
	return methods
}

func extractReturnType(sig string) string {
	i := strings.Index(sig, "->")
	if i < 0 {
		return ""
	}
	rest := strings.TrimSpace(sig[i+2:])
	if j := strings.Index(rest, ":"); j >= 0 {
		rest = rest[:j]
	}
	return strings.TrimSpace(rest)
}

func splitParamsAware(inner string) []string {
	var params []string
	for inner != "" {
		part, rest, _ := cutTopLevel(inner, ',')
		part = strings.TrimSpace(part)
		if part != "" && !strings.HasPrefix(part, "*") {
			params = append(params, part)
		}
		inner = rest
	}
	return params
}

// cutTopLevel ignores separators in nested types, metadata calls and strings.
func cutTopLevel(inner string, separator byte) (string, string, bool) {
	depth, quote := 0, byte(0)
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if quote != 0 {
			if ch == '\\' {
				i++
			} else if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '(' || ch == '[' || ch == '{' {
			depth++
		} else if ch == ')' || ch == ']' || ch == '}' {
			depth--
		} else if ch == separator && depth == 0 {
			return inner[:i], inner[i+1:], true
		}
	}
	return inner, "", false
}
