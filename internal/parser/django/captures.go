package django

import (
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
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

// Compile regex routes into a bounded set of templates. Ordinary path()
// literals must never be interpreted as regexes (notably dots and '+').
const maxVariants = 64

type pathExpansion struct {
	args        []string
	synthetic   map[string]bool
	reserved    map[string]bool
	next        int
	approximate bool
	budget      int
}

func expandRoute(raw string, regex bool, args []string) ([]string, pathExpansion) {
	if !regex {
		return []string{raw}, pathExpansion{}
	}
	x := pathExpansion{args: args, budget: 4096, reserved: map[string]bool{}}
	tree, err := syntax.Parse(raw, syntax.Perl)
	if err == nil {
		for _, name := range tree.CapNames() {
			x.reserved[name] = true
		}
		for _, name := range args {
			x.reserved[name] = true
		}
		if paths := x.expand(tree); len(paths) > 0 {
			return paths, x
		}
	}
	// For Python-only constructs such as lookarounds, retain stable literal
	// segments. Flag the fallback instead of discarding an entire operation.
	x.next = 0
	x.synthetic = nil
	x.approximate = true
	parts := strings.Split(raw, "/")
	for i, v := range parts {
		if strings.ContainsAny(v, `\()[]|?+*{}^$`) {
			parts[i] = x.placeholder()
		}
	}
	return []string{strings.Join(parts, "/")}, x
}

func (x *pathExpansion) placeholder() string {
	x.next++
	x.approximate = true
	if x.synthetic == nil {
		x.synthetic = map[string]bool{}
	}
	name := "arg" + strconv.Itoa(x.next)
	for x.reserved[name] {
		x.next++
		name = "arg" + strconv.Itoa(x.next)
	}
	x.synthetic[name] = true
	return "{" + name + "}"
}

func product(left, right []string) []string {
	if len(right) == 0 || len(left) > maxVariants/len(right) {
		return nil
	}
	out := make([]string, 0, len(left)*len(right))
	for _, a := range left {
		for _, b := range right {
			if len(a)+len(b) > 8192 {
				return nil
			}
			out = append(out, a+b)
		}
	}
	return out
}

func (x *pathExpansion) expand(r *syntax.Regexp) []string {
	x.budget--
	if x.budget < 0 {
		return nil
	}
	switch r.Op {
	case syntax.OpBeginLine, syntax.OpBeginText, syntax.OpEndLine, syntax.OpEndText, syntax.OpEmptyMatch:
		return []string{""}
	case syntax.OpLiteral:
		return []string{string(r.Rune)}
	case syntax.OpCapture:
		if r.Name != "" {
			if isDjangoIntRegex(r.Sub[0].String()) {
				return []string{"<int:" + r.Name + ">"}
			}
			return []string{"{" + r.Name + "}"}
		}
		x.next++
		name := "arg" + strconv.Itoa(x.next)
		if r.Cap > 0 && r.Cap <= len(x.args) {
			name = x.args[r.Cap-1]
		}
		return []string{"{" + name + "}"}
	case syntax.OpCharClass:
		var values []string
		for i := 0; i < len(r.Rune); i += 2 {
			lo, hi := r.Rune[i], r.Rune[i+1]
			if int(hi-lo)+1 > maxVariants-len(values) {
				return []string{x.placeholder()}
			}
			for c := lo; c <= hi; c++ {
				values = append(values, string(c))
			}
		}
		return values
	case syntax.OpAlternate:
		var out []string
		for _, child := range r.Sub {
			v := x.expand(child)
			if len(v) == 0 || len(out)+len(v) > maxVariants {
				return nil
			}
			out = append(out, v...)
		}
		return out
	case syntax.OpConcat:
		out := []string{""}
		for _, child := range r.Sub {
			out = product(out, x.expand(child))
			if len(out) == 0 {
				return nil
			}
		}
		return out
	case syntax.OpQuest, syntax.OpStar, syntax.OpPlus, syntax.OpRepeat:
		child := r.Sub[0]
		if child.Op == syntax.OpCapture && child.Name == "" && child.Sub[0].Op == syntax.OpLiteral {
			child = child.Sub[0]
		}
		min, max := r.Min, r.Max
		switch r.Op {
		case syntax.OpQuest:
			min, max = 0, 1
		case syntax.OpStar:
			min, max = 0, -1
		case syntax.OpPlus:
			min, max = 1, -1
		}
		// A variable-width run is one path parameter, not an array of
		// independently named characters. Keep the empty case when optional.
		if max < 0 && child.Op != syntax.OpLiteral && child.Op != syntax.OpCapture {
			v := x.placeholder()
			if min == 0 {
				return []string{"", v}
			}
			return []string{v}
		}
		if max < 0 {
			x.approximate = true
			max = 1
			if min > 1 {
				max = min
			}
		}
		part := x.expand(child)
		if len(part) == 0 {
			return nil
		}
		if max > 64 || max > 1 && strings.Contains(part[0], "{") {
			return []string{x.placeholder()}
		}
		var out []string
		values := []string{""}
		for i := 0; i <= max; i++ {
			if i >= min {
				if len(out)+len(values) > maxVariants {
					return []string{x.placeholder()}
				}
				out = append(out, values...)
			}
			if i < max {
				values = product(values, part)
				if len(values) == 0 {
					return []string{x.placeholder()}
				}
			}
		}
		return out
	}
	return []string{x.placeholder()}
}
