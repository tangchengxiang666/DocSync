package source

import "strings"

// PythonArgs splits simple Python arguments and skips dynamic splats.
func PythonArgs(inner string) []string {
	var params []string
	for inner != "" {
		part, rest, _ := CutPython(inner, ',')
		part = strings.TrimSpace(part)
		if part != "" && !strings.HasPrefix(part, "*") {
			params = append(params, part)
		}
		inner = rest
	}
	return params
}

// CutPython ignores separators in nested types, metadata calls and strings.
func CutPython(inner string, separator byte) (string, string, bool) {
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
		if ch == separator && depth == 0 {
			return inner[:i], inner[i+1:], true
		}
		if ch == '(' || ch == '[' || ch == '{' {
			depth++
		} else if ch == ')' || ch == ']' || ch == '}' {
			depth--
		}
	}
	return inner, "", false
}
