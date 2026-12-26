package springboot

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

var (
	constraintStart  = regexp.MustCompile(`\{([\w.-]+):`)
	catchAllVariable = regexp.MustCompile(`\{\*([\w.-]+)\}$`)
)

// Spring's {name:regex} is one URI variable, even if its expression contains
// a repetition such as {2,4}, an escaped brace or a character class.
func normalizePathConstraints(path string) (string, map[string]string) {
	var out strings.Builder
	var patterns map[string]string
	for {
		m := constraintStart.FindStringSubmatchIndex(path)
		if m == nil {
			break
		}
		expr := path[m[1]:]
		end := pathnorm.ConstraintEnd(expr, '{', '}')
		if end < 0 {
			break
		}
		name := path[m[2]:m[3]]
		out.WriteString(path[:m[3]])
		out.WriteByte('}')
		if patterns == nil {
			patterns = map[string]string{}
		}
		patterns[name] = expr[:end]
		path = expr[end+1:]
	}
	if patterns == nil {
		return path, nil
	}
	out.WriteString(path)
	return out.String(), patterns
}
