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

var decoStart = regexp.MustCompile(`@(\w+)\.(get|post|put|delete|patch)\s*\(`)

var statusLiteral = regexp.MustCompile(`^(?:(?:\w+\.)*HTTP_)?([1-5][0-9]{2})(?:_[A-Z][A-Z0-9_]*)?$`)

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
		if len(decoText) >= 2 {
			args := decoText[1 : len(decoText)-1]
			r.responseModel = keywordValue(args, "response_model")
			if m := statusLiteral.FindStringSubmatch(keywordValue(args, "status_code")); m != nil {
				r.statusCode = m[1]
			}
			deps := keywordValue(args, "dependencies")
			if strings.HasPrefix(deps, "[") && strings.HasSuffix(deps, "]") {
				r.dependencies = splitParamsAware(deps[1 : len(deps)-1])
			}
		}
		if p := extractRoutePath(decoText); p != "" {
			r.path = p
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
