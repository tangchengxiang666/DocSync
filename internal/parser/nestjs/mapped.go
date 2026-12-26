package nestjs

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

var (
	bodyFields = regexp.MustCompile(`@Body\s*\(\s*['"]([^'"]+)['"](?:\s*,[^)]*)?\s*\)\s*\w+\??\s*:\s*([^,)=;]+)`)
	mappedCall = regexp.MustCompile(`^(PartialType|PickType|OmitType|IntersectionType)\s*\(`)
	mappedName = regexp.MustCompile(`^\w+$`)
	mappedKey  = regexp.MustCompile(`^['"]([^'"]+)['"]$`)
)

type dtoBase struct {
	name       string
	transforms []dtoTransform
}

type dtoTransform struct {
	kind string
	keys map[string]bool
}

// Unwrap nested calls inside-out, retaining the real base for incremental scans.
// Only literal key lists can be selected safely without executing TypeScript.
func mappedBases(expr string, depth int) []dtoBase {
	if depth > maxDepth {
		return nil
	}
	expr = strings.TrimSpace(expr)
	m := mappedCall.FindStringSubmatch(expr)
	if m == nil {
		if mappedName.MatchString(expr) {
			return []dtoBase{{name: expr}}
		}
		return nil
	}
	end := readBalancedParen(expr, len(m[0])-1)
	if end <= len(m[0]) || expr[end-1] != ')' {
		return nil
	}
	arg := strings.TrimSpace(expr[len(m[0]) : end-1])
	op := dtoTransform{kind: m[1]}
	if op.kind == "IntersectionType" {
		var bases []dtoBase
		for arg != "" {
			head, tail, found := splitMappedArgument(arg)
			bases = append(bases, mappedBases(head, depth+1)...)
			if !found {
				break
			}
			arg = strings.TrimSpace(tail)
		}
		return bases
	}
	if op.kind != "PartialType" {
		base, rest, found := splitMappedArgument(arg)
		if !found {
			return nil
		}
		keys := strings.TrimSpace(strings.TrimSuffix(rest, ","))
		keys = strings.TrimSpace(strings.TrimSuffix(keys, "as const"))
		if !strings.HasPrefix(keys, "[") || !strings.HasSuffix(keys, "]") {
			return nil
		}
		op.keys = map[string]bool{}
		for _, key := range strings.Split(keys[1:len(keys)-1], ",") {
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			parts := mappedKey.FindStringSubmatch(key)
			if parts == nil {
				return nil
			}
			op.keys[parts[1]] = true
		}
		arg = base
	}
	bases := mappedBases(arg, depth+1)
	for i := range bases {
		bases[i].transforms = append(bases[i].transforms, op)
	}
	return bases
}

// Skip commas inside a nested mapped type, including its literal key array.
func splitMappedArgument(arg string) (string, string, bool) {
	start := 0
	if inner := mappedCall.FindString(arg); inner != "" {
		start = readBalancedParen(arg, len(inner)-1)
	}
	head, tail, ok := strings.Cut(arg[start:], ",")
	return arg[:start] + head, tail, ok
}

func (op dtoTransform) apply(props map[string]*ir.Schema) {
	for key, prop := range props {
		switch op.kind {
		case "PartialType":
			prop.Required = false
		case "PickType", "OmitType":
			if op.keys[key] != (op.kind == "PickType") {
				delete(props, key)
			}
		}
	}
}
