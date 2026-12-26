package aspnet

import (
	"regexp"
	"strings"
)

var (
	resultStatus = regexp.MustCompile(`(?:\breturn\s+|=>\s*)(?:this\.)?StatusCode\s*\(\s*(?:StatusCodes\.Status([1-5]\d\d)\w+|([1-5]\d\d))\s*[,)]`)
	resultOK     = regexp.MustCompile(`(?:\breturn\s+|=>\s*)(?:this\.)?Ok\s*\(`)
)

// Read just this action, including expression-bodied methods. Ignore quoted
// examples and comments so they cannot introduce response codes.
func actionStatusCodes(lines []string, attr int) []string {
	var b strings.Builder
	depth := 0
	block := false
	var quote byte
outer:
	for j := attr; j < len(lines); j++ {
		line := lines[j]
		if j > attr && reHttpVerb.MatchString(strings.TrimSpace(line)) {
			break
		}
		for i := 0; i < len(line); i++ {
			ch := line[i]
			switch {
			case block:
				if strings.HasPrefix(line[i:], "*/") {
					block = false
					i++
				}
			case quote != 0:
				if ch == '\\' {
					i++
				} else if ch == quote {
					quote = 0
				}
			case ch == '"' || ch == '\'':
				quote = ch
				b.WriteByte(' ')
			case strings.HasPrefix(line[i:], "//"):
				i = len(line)
			case strings.HasPrefix(line[i:], "/*"):
				block = true
				i++
			default:
				b.WriteByte(ch)
				switch ch {
				case '{':
					depth++
				case '}':
					depth--
					if depth <= 0 {
						break outer
					}
				case ';':
					if depth == 0 {
						break outer
					}
				}
			}
		}
		b.WriteByte('\n')
	}
	var codes []string
	body := b.String()
	for _, m := range resultStatus.FindAllStringSubmatch(body, -1) {
		codes = append(codes, m[1]+m[2])
	}
	if len(codes) > 0 && resultOK.MatchString(body) {
		codes = append(codes, "200")
	}
	return codes
}
