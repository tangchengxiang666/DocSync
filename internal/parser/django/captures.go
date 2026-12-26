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

var literalGroup = regexp.MustCompile(`^[a-zA-Z0-9_/-]+(?:\|[a-zA-Z0-9_/-]+)*$`)

// OpenAPI cannot enumerate unbounded repetitions. Keep zero (when allowed)
// and one occurrence as representative paths. Never emit a regex quantifier.
func expandOptionalGroups(raw string) []string {
	const maxVariants = 64
	paths := []string{""}
	last := 0
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' {
			i++
			continue
		}
		if raw[i] != '(' {
			continue
		}
		end := pathnorm.ConstraintEnd(raw[i+1:], '(', ')')
		if end < 0 {
			break
		}
		end += i + 1
		group := raw[i+1 : end]
		next := end + 1
		var quant byte
		if next < len(raw) && strings.ContainsRune("?*+", rune(raw[next])) {
			quant = raw[next]
			next++
		}
		literal, nonCapturing := strings.CutPrefix(group, "?:")
		var variants []string
		if quant == '?' || quant == '*' {
			variants = append(variants, "")
		}
		switch {
		case literalGroup.MatchString(literal) && (nonCapturing || quant != 0 || strings.Contains(literal, "|")):
			variants = append(variants, strings.Split(literal, "|")...)
		case !nonCapturing:
			// Leave the capture intact for nameCaptures and converter inference.
			variants = append(variants, raw[i:end+1])
		default:
			// A complex non-capturing group cannot be used as a path literal.
			if len(variants) == 0 {
				return nil
			}
		}
		var expanded []string
		for _, base := range paths {
			prefix := base + raw[last:i]
			for _, v := range variants {
				if len(expanded) == maxVariants {
					break
				}
				expanded = append(expanded, prefix+v)
			}
		}
		paths = expanded
		last = next
		i = next - 1
	}
	for i := range paths {
		paths[i] += raw[last:]
	}
	return paths
}
