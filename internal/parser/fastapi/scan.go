package fastapi

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type pyFile struct {
	path string
	src  string
}

type routerKey struct {
	file, name string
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
		files = append(files, pyFile{path: pathnormFile(path), src: string(data)})
		return nil
	})
	return files, err
}

func pathnormFile(path string) string {
	p, _ := filepath.Abs(path)
	return strings.ReplaceAll(p, "\\", "/")
}

func twoPhaseScan(files []pyFile) (map[string]*pyClass, map[string]routerInfo, map[string]string, []routeInfo) {
	raw := map[string]*pyClass{}
	routersByKey := map[routerKey]routerInfo{}
	var routes []routeInfo
	for _, f := range files {
		parseAllClasses(f.src, f.path, raw)
		parseRoutersPerFile(f.src, f.path, routersByKey)
		routes = append(routes, parseRoutesAdvanced(f.src, f.path)...)
	}
	idx := resolveModelClasses(raw)
	prefixesByKey := resolveIncludePrefixes(files, routersByKey)
	prefixes := mapRouterPrefixes(prefixesByKey)
	routers := map[string]routerInfo{}
	for k, ri := range routersByKey {
		routers[k.name] = ri
	}
	return idx, routers, prefixes, routes
}

func parseAllClasses(src, file string, raw map[string]*pyClass) {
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

func parseRoutersPerFile(src, file string, routers map[routerKey]routerInfo) {
	re := regexp.MustCompile(`(\w+)\s*=\s*APIRouter\s*\(([^)]*)\)`)
	for _, m := range re.FindAllStringSubmatch(src, -1) {
		prefix := extractRouterPrefix(m[2])
		routers[routerKey{file: file, name: m[1]}] = routerInfo{name: m[1], prefix: prefix}
	}
}

func extractRouterPrefix(args string) string {
	if i := strings.Index(args, `prefix=`); i >= 0 {
		rest := args[i+len(`prefix=`):]
		for _, q := range []byte{'"', '\''} {
			if len(rest) > 0 && rest[0] == q {
				if j := strings.IndexByte(rest[1:], q); j >= 0 {
					return rest[1 : j+1]
				}
			}
		}
	}
	return ""
}

func resolveIncludePrefixes(files []pyFile, routers map[routerKey]routerInfo) map[routerKey]string {
	out := map[routerKey]string{}
	appNames := map[string]string{} // file -> app var, default "app"
	for _, f := range files {
		if strings.Contains(f.src, "FastAPI(") {
			if m := regexp.MustCompile(`(\w+)\s*=\s*FastAPI\s*\(`).FindStringSubmatch(f.src); len(m) > 1 {
				appNames[f.path] = m[1]
			}
		}
		host := appNames[f.path]
		if host == "" {
			host = "app"
		}
		out[routerKey{f.path, host}] = ""
	}
	re := regexp.MustCompile(`(\w+)\.include_router\s*\(\s*(\w+)\s*(?:,\s*prefix\s*=\s*['"]([^'"]+)['"])?`)
	for _, f := range files {
		host := appNames[f.path]
		if host == "" {
			host = "app"
		}
		for _, m := range re.FindAllStringSubmatch(f.src, -1) {
			h := m[1]
			rvar := m[2]
			extra := ""
			if len(m) > 3 {
				extra = m[3]
			}
			base := out[routerKey{f.path, h}]
			rp := ""
			for k, ri := range routers {
				for _, n := range routerRefNames(f, rvar) {
					if k.name == n && ri.prefix != "" {
						rp = ri.prefix
					}
				}
			}
			combined := irJoin(irJoin(base, extra), rp)
			names := routerRefNames(f, rvar)
			out[routerKey{f.path, rvar}] = combined
			for k := range routers {
				for _, n := range names {
					if k.name == n {
						out[k] = combined
					}
				}
			}
		}
	}
	for k, ri := range routers {
		if out[k] == "" {
			out[k] = ri.prefix
		}
	}
	return out
}

func routerRefNames(f pyFile, ref string) []string {
	names := []string{ref}
	if strings.Contains(f.src, "import router as "+ref) {
		names = append(names, "router")
	}
	if strings.Contains(f.src, "from users import router as "+ref) {
		names = append(names, "router")
	}
	re := regexp.MustCompile(`import\s+(\w+)\s+as\s+` + regexp.QuoteMeta(ref))
	if m := re.FindStringSubmatch(f.src); len(m) > 1 {
		names = append(names, m[1])
	}
	return names
}

func mapRouterPrefixes(m map[routerKey]string) map[string]string {
	// legacy map for buildEndpoints: best-effort by router name only
	out := map[string]string{"app": ""}
	for k, v := range m {
		if existing, ok := out[k.name]; !ok || len(v) > len(existing) {
			out[k.name] = v
		}
	}
	return out
}

func irJoin(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	if !strings.HasPrefix(b, "/") {
		b = "/" + b
	}
	return strings.TrimSuffix(a, "/") + b
}

var decoStart = regexp.MustCompile(`@(\w+)\.(get|post|put|delete|patch)\s*\(`)

func parseRoutesAdvanced(src, file string) []routeInfo {
	var out []routeInfo
	src = strings.ReplaceAll(src, "\r\n", "\n")
	pos := 0
	for {
		loc := decoStart.FindStringSubmatchIndex(src[pos:])
		if loc == nil {
			break
		}
		start := pos + loc[0]
		routerVar := src[pos+loc[2] : pos+loc[3]]
		method := strings.ToUpper(src[pos+loc[4] : pos+loc[5]])
		decoEnd := start + strings.Index(src[start:], "(") + 1
		decoText, end := readBalanced(src, decoEnd-1)
		decoEnd = end
		sigStart := strings.Index(src[decoEnd:], "def ")
		if sigStart < 0 {
			sigStart = strings.Index(src[decoEnd:], "async def ")
		}
		if sigStart < 0 {
			pos = decoEnd
			continue
		}
		sigStart += decoEnd
		sigLine := strings.Count(src[:sigStart], "\n") + 1
		openRel := strings.Index(src[sigStart:], "(")
		if openRel < 0 {
			pos = decoEnd
			continue
		}
		popen := openRel + sigStart
		_, sigEnd := readBalanced(src, popen)
		if sigEnd <= sigStart {
			pos = decoEnd
			continue
		}
		sig := src[sigStart:sigEnd]
		if tail := src[sigEnd:]; strings.Contains(tail, "->") {
			if j := strings.Index(tail, ":"); j > 0 {
				sig += tail[:j]
			}
		}
		r := routeInfo{
			method: method, routerVar: routerVar, file: file,
			handler: strings.TrimSpace(strings.TrimPrefix(src[sigStart:popen], "def ")),
			line:    strings.Count(src[:start], "\n") + 1, funcLine: sigLine,
		}
		if p := extractRoutePath(decoText); p != "" {
			r.path = p
		}
		if rm := extractDecoKw(decoText, "response_model"); rm != "" {
			r.responseModel = rm
		}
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
		out = append(out, r)
		pos = sigEnd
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

func extractRoutePath(deco string) string {
	re := regexp.MustCompile(`['"]([^'"]+)['"]`)
	if m := re.FindStringSubmatch(deco); len(m) > 1 {
		return m[1]
	}
	return ""
}

func extractDecoKw(deco, key string) string {
	i := strings.Index(deco, key+"=")
	if i < 0 {
		return ""
	}
	rest := strings.TrimSpace(deco[i+len(key)+1:])
	rest = strings.TrimLeft(rest, "= ")
	parts := strings.FieldsFunc(rest, func(r rune) bool {
		return r == ',' || r == ')'
	})
	if len(parts) == 0 {
		return ""
	}
	return strings.Trim(parts[0], " ")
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
	depth, quote := 0, byte(0)
	start := 0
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
		} else if ch == ',' && depth == 0 {
			params = append(params, strings.TrimSpace(inner[start:i]))
			start = i + 1
		}
	}
	if start < len(inner) {
		params = append(params, strings.TrimSpace(inner[start:]))
	}
	var out []string
	for _, p := range params {
		if p != "" && !strings.HasPrefix(p, "*") {
			out = append(out, p)
		}
	}
	return out
}
