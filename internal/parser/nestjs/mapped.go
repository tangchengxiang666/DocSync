package nestjs

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

var (
	bodyFields = regexp.MustCompile(`@Body\s*\(\s*['"]([^'"]+)['"](?:\s*,[^)]*)?\s*\)\s*\w+\??\s*:\s*([^,)=;]+)`)
	mappedCall = regexp.MustCompile(`^(PartialType|PickType|OmitType)\s*\(`)
	mappedName = regexp.MustCompile(`^\w+$`)
	mappedKey  = regexp.MustCompile(`^['"]([^'"]+)['"]$`)
)

type dtoTransform struct {
	kind string
	keys map[string]bool
}

// Unwrap nested calls inside-out, retaining the real base for incremental scans.
// Only literal key lists can be selected safely without executing TypeScript.
func mappedBase(expr string, depth int) (string, []dtoTransform) {
	if depth > maxDepth {
		return "", nil
	}
	expr = strings.TrimSpace(expr)
	m := mappedCall.FindStringSubmatch(expr)
	if m == nil {
		if mappedName.MatchString(expr) {
			return expr, nil
		}
		return "", nil
	}
	end := readBalancedParen(expr, len(m[0])-1)
	if end <= len(m[0]) || expr[end-1] != ')' {
		return "", nil
	}
	arg := strings.TrimSpace(expr[len(m[0]) : end-1])
	op := dtoTransform{kind: m[1]}
	if op.kind != "PartialType" {
		// Skip commas inside an inner mapped base.
		start := 0
		if inner := mappedCall.FindString(arg); inner != "" {
			start = readBalancedParen(arg, len(inner)-1)
		}
		split := strings.IndexByte(arg[start:], ',')
		if split < 0 {
			return "", nil
		}
		keys := strings.TrimSpace(strings.TrimSuffix(arg[start+split+1:], ","))
		keys = strings.TrimSpace(strings.TrimSuffix(keys, "as const"))
		if !strings.HasPrefix(keys, "[") || !strings.HasSuffix(keys, "]") {
			return "", nil
		}
		op.keys = map[string]bool{}
		for _, key := range strings.Split(keys[1:len(keys)-1], ",") {
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			parts := mappedKey.FindStringSubmatch(key)
			if parts == nil {
				return "", nil
			}
			op.keys[parts[1]] = true
		}
		arg = arg[:start+split]
	}
	base, ops := mappedBase(arg, depth+1)
	if base == "" {
		return "", nil
	}
	return base, append(ops, op)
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
