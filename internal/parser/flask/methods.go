package flask

import (
	"cmp"
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/parser/source"
)

var (
	methodBranch  = regexp.MustCompile(`^(if|elif|else)\b(.*)$`)
	methodCompare = regexp.MustCompile(`^(?:request\.method\s*(==|!=)\s*['"]([A-Za-z]+)['"]|['"]([A-Za-z]+)['"]\s*(==|!=)\s*request\.method)$`)
	methodIn      = regexp.MustCompile(`^request\.method\s+(not\s+)?in\s*[\[({]((?:\s*['"][A-Za-z]+['"]\s*,)*\s*['"][A-Za-z]+['"]\s*,?\s*)[\])}]$`)
)

// Unknown conditions keep both paths reachable. A method comparison, on
// the other hand, can rule out either the suite or the rest of the chain.
func methodCondition(expr, method string) (match, known bool) {
	if strings.HasPrefix(expr, "(") && strings.HasSuffix(expr, ")") {
		expr = strings.TrimSpace(expr[1 : len(expr)-1])
	}
	if m := methodCompare.FindStringSubmatch(expr); m != nil {
		matches := cmp.Or(m[2], m[3]) == method
		if cmp.Or(m[1], m[4]) == "!=" {
			matches = !matches
		}
		return matches, true
	}
	if m := methodIn.FindStringSubmatch(expr); m != nil {
		for _, v := range reStringLit.FindAllStringSubmatch(m[2], -1) {
			if v[1] == method {
				return m[1] == "", true
			}
		}
		return m[1] != "", true
	}
	return false, false
}

func methodBody(body, method string) string {
	if !strings.Contains(body, "request.method") {
		return body
	}
	// Keep a multiline return or predicate together as a single statement.
	var lines []string
	for body != "" {
		line, rest, _ := source.CutPython(body, '\n')
		if strings.TrimSpace(line) != "" {
			lines = append(lines, strings.ReplaceAll(line, "\n", " "))
		}
		body = rest
	}
	var out strings.Builder
	selectMethodSuite(&out, lines, method, 0)
	return out.String()
}

func indentation(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

// Report a definite return only when every reachable branch terminates.
// This also handles a method guard followed by an unconditional fallback.
func selectMethodSuite(out *strings.Builder, lines []string, method string, depth int) bool {
	if len(lines) == 0 {
		return false
	}
	base := indentation(lines[0])
	for len(lines) > 0 {
		line := strings.TrimSpace(lines[0])
		if depth >= 64 || indentation(lines[0]) != base || !strings.HasPrefix(line, "if") {
			out.WriteString(lines[0])
			out.WriteByte('\n')
			if indentation(lines[0]) == base && returnLine.MatchString(line) {
				return true
			}
			lines = lines[1:]
			continue
		}
		remaining, allReturn := true, true
		first := true
		for len(lines) > 0 && indentation(lines[0]) == base {
			head, inline, ok := source.CutPython(strings.TrimSpace(lines[0]), ':')
			branch := methodBranch.FindStringSubmatch(head)
			if !ok || branch == nil || (branch[1] == "if") != first {
				break
			}
			first = false
			end := 1
			for end < len(lines) && indentation(lines[end]) > base {
				end++
			}
			suite := lines[1:end]
			if strings.TrimSpace(inline) != "" {
				suite = []string{strings.TrimSpace(inline)}
			}
			lines = lines[end:]
			match, known := methodCondition(strings.TrimSpace(branch[2]), method)
			if branch[1] == "else" {
				match, known = true, true
			}
			if remaining && (match || !known) {
				if !known {
					// The condition itself may read request.args, headers, etc.
					out.WriteString(head)
					out.WriteString(":\n")
				}
				if !selectMethodSuite(out, suite, method, depth+1) {
					allReturn = false
				}
				remaining = !known
			}
		}
		if first { // A name beginning with "if", not a branch.
			out.WriteString(lines[0] + "\n")
			lines = lines[1:]
		} else if !remaining && allReturn {
			return true
		}
	}
	return false
}
