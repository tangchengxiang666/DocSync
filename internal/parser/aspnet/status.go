package aspnet

import (
	"regexp"
	"strings"
)

var (
	resultStatus = regexp.MustCompile(`(?:\breturn\s+|=>\s*)(?:this\.)?StatusCode\s*\(\s*(?:StatusCodes\.Status([1-5]\d\d)\w+|([1-5]\d\d))\s*[,)]`)
	resultHelper = regexp.MustCompile(`(?:\breturn\s+|=>\s*)(?:this\.)?(Ok|Created|CreatedAtAction|CreatedAtRoute|Accepted|AcceptedAtAction|AcceptedAtRoute|NoContent)\s*\(`)
	helperCodes  = map[string]string{"Ok": "200", "Created": "201", "CreatedAtAction": "201", "CreatedAtRoute": "201", "Accepted": "202", "AcceptedAtAction": "202", "AcceptedAtRoute": "202", "NoContent": "204"}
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
	for _, m := range resultHelper.FindAllStringSubmatch(body, -1) {
		codes = append(codes, helperCodes[m[1]])
	}
	return codes
}
