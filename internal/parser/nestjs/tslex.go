package nestjs

import "strings"

// stripCommentsOnly removes // and /* */ comments without altering string literals.
func stripCommentsOnly(src string) string {
	b := []byte(src)
	i := 0
	inLine := false
	inBlock := false
	quote := byte(0)
	for i < len(b) {
		if quote != 0 {
			if b[i] == quote && (i == 0 || b[i-1] != '\\') {
				quote = 0
			}
			i++
			continue
		}
		if inLine {
			if b[i] == '\n' {
				inLine = false
			} else {
				b[i] = ' '
			}
			i++
			continue
		}
		if inBlock {
			if b[i] == '*' && i+1 < len(b) && b[i+1] == '/' {
				b[i] = ' '
				b[i+1] = ' '
				i += 2
				inBlock = false
				continue
			}
			if b[i] != '\n' {
				b[i] = ' '
			}
			i++
			continue
		}
		if b[i] == '"' || b[i] == '\'' || b[i] == '`' {
			quote = b[i]
			i++
			continue
		}
		if b[i] == '/' && i+1 < len(b) {
			if b[i+1] == '/' {
				b[i] = ' '
				b[i+1] = ' '
				i += 2
				inLine = true
				continue
			}
			if b[i+1] == '*' {
				b[i] = ' '
				b[i+1] = ' '
				i += 2
				inBlock = true
				continue
			}
		}
		i++
	}
	return string(b)
}

// activeSource replaces comments and string literals with spaces (same length) so regex scans ignore them.
func activeSource(src string) string {
	b := []byte(src)
	i := 0
	inLine := false
	inBlock := false
	quote := byte(0)
	for i < len(b) {
		if inLine {
			if b[i] == '\n' {
				inLine = false
			} else {
				b[i] = ' '
			}
			i++
			continue
		}
		if inBlock {
			if b[i] == '*' && i+1 < len(b) && b[i+1] == '/' {
				b[i] = ' '
				b[i+1] = ' '
				i += 2
				inBlock = false
				continue
			}
			if b[i] != '\n' {
				b[i] = ' '
			}
			i++
			continue
		}
		if quote != 0 {
			if b[i] == quote && (i == 0 || b[i-1] != '\\') {
				quote = 0
			} else if b[i] != '\n' {
				b[i] = ' '
			}
			i++
			continue
		}
		if b[i] == '/' && i+1 < len(b) {
			if b[i+1] == '/' {
				b[i] = ' '
				b[i+1] = ' '
				i += 2
				inLine = true
				continue
			}
			if b[i+1] == '*' {
				b[i] = ' '
				b[i+1] = ' '
				i += 2
				inBlock = true
				continue
			}
		}
		if b[i] == '"' || b[i] == '\'' || b[i] == '`' {
			quote = b[i]
			b[i] = ' '
			i++
			continue
		}
		i++
	}
	return string(b)
}

func extractTypeBodyLex(src, decl string) string {
	i := strings.Index(src, decl)
	if i < 0 {
		return ""
	}
	rest := src[i+len(decl):]
	j := strings.Index(rest, "{")
	if j < 0 {
		return ""
	}
	depth := 0
	quote := byte(0)
	inLine, inBlock := false, false
	for k := j; k < len(rest); k++ {
		ch := rest[k]
		if inLine {
			if ch == '\n' {
				inLine = false
			}
			continue
		}
		if inBlock {
			if ch == '*' && k+1 < len(rest) && rest[k+1] == '/' {
				k++
				inBlock = false
			}
			continue
		}
		if quote != 0 {
			if ch == quote && (k == 0 || rest[k-1] != '\\') {
				quote = 0
			}
			continue
		}
		if ch == '/' && k+1 < len(rest) {
			if rest[k+1] == '/' {
				inLine = true
				continue
			}
			if rest[k+1] == '*' {
				inBlock = true
				k++
				continue
			}
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			quote = byte(ch)
			continue
		}
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return rest[j+1 : k]
			}
		}
	}
	return ""
}

func readBalancedParen(src string, open int) int {
	if open >= len(src) || src[open] != '(' {
		return open
	}
	depth, quote := 0, byte(0)
	inLine, inBlock := false, false
	for i := open; i < len(src); i++ {
		ch := src[i]
		if inLine {
			if ch == '\n' {
				inLine = false
			}
			continue
		}
		if inBlock {
			if ch == '*' && i+1 < len(src) && src[i+1] == '/' {
				i++
				inBlock = false
			}
			continue
		}
		if quote != 0 {
			if ch == quote && (i == 0 || src[i-1] != '\\') {
				quote = 0
			}
			continue
		}
		if ch == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				inLine = true
				continue
			}
			if src[i+1] == '*' {
				inBlock = true
				i++
				continue
			}
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			quote = ch
			continue
		}
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return len(src)
}