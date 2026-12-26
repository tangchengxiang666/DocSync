package django

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

var argName = regexp.MustCompile(`^[a-zA-Z_]\w*$`)

func positionalArgs(line string) []string {
	_, sig, ok := strings.Cut(line, "(")
	if !ok {
		return nil
	}
	sig, _, _ = strings.Cut(sig, ")")
	args := strings.Split(sig, ",")
	var names []string
	for _, arg := range args[1:] {
		name, _, _ := strings.Cut(arg, ":")
		name, _, _ = strings.Cut(name, "=")
		name = strings.TrimSpace(name)
		if !argName.MatchString(name) {
			break
		}
		names = append(names, name)
	}
	return names
}

// Unnamed regex captures are positional. Prefer the view signature and
// use stable synthetic names for *args or other unresolved parameters.
func nameCaptures(raw string, args []string) string {
	var b strings.Builder
	index := 0
	inClass := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if ch == '\\' && i+1 < len(raw) {
			b.WriteString(raw[i : i+2])
			i++
			continue
		}
		if ch == '[' {
			inClass = true
		}
		if ch == ']' {
			inClass = false
		}
		if inClass || ch != '(' {
			b.WriteByte(ch)
			continue
		}
		rest := raw[i+1:]
		end := pathnorm.ConstraintEnd(rest, '(', ')')
		if end < 0 {
			b.WriteString(raw[i:])
			break
		}
		if strings.HasPrefix(rest, "?") {
			b.WriteString(raw[i : i+end+2])
		} else {
			name := "arg" + strconv.Itoa(index+1)
			if index < len(args) {
				name = args[index]
			}
			// Unlike <int:id>, a positional regex capture is passed as a string.
			b.WriteString("{" + name + "}")
			index++
		}
		i += end + 1
	}
	return b.String()
}
