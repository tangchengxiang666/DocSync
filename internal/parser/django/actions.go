package django

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/source"
)

// Custom actions bypass the CRUD mixins. Keep the method source together
// with its decorator so an inherited action uses the concrete ViewSet's
// serializer only when it actually calls self.get_serializer().
type actionSource struct {
	serializer, body, code string
}

var (
	actionSerializer  = regexp.MustCompile(`\bserializer_class\s*=\s*(?:\w+\.)*(\w+)`)
	serializerCall    = regexp.MustCompile(`(?m)(?:^[ \t]*(\w+)\s*=\s*)?\b(?:\w+\.)*(get_serializer|\w+Serializer)\s*\(`)
	actionResponse    = regexp.MustCompile(`\breturn\s+(?:\w+\.)*Response\s*\(`)
	actionStatus      = regexp.MustCompile(`^(?:\w+\.)*HTTP_([1-5]\d\d)_\w+$`)
	requestData       = regexp.MustCompile(`\brequest\.data\b`)
	requestKey        = regexp.MustCompile(`^\s*(\[|\.get\s*\()\s*['"]([^'"]+)['"]`)
	requestAssignment = regexp.MustCompile(`(?m)^[ \t]*(\w+)\s*=\s*(?:self\.)?$`)
)

func readAction(decorator, signature, rest string, indent int) (*actionSource, string) {
	var block strings.Builder
	block.WriteString(signature)
	for rest != "" {
		line, tail, _ := strings.Cut(rest, "\n")
		if strings.TrimSpace(line) != "" && len(line)-len(strings.TrimLeft(line, " \t")) <= indent && !strings.HasPrefix(strings.TrimSpace(line), ")") {
			break
		}
		block.WriteByte('\n')
		block.WriteString(line)
		rest = tail
	}
	_, body, _ := source.CutPython(block.String(), ':')
	a := &actionSource{body: body, code: source.PythonCode(body)}
	if m := actionSerializer.FindStringSubmatch(source.PythonCode(decorator)); m != nil {
		a.serializer = m[1]
	}
	return a, rest
}

func (v viewSet) serializerChanged(changed map[string]bool) bool {
	if changed[v.serializer] {
		return true
	}
	for _, action := range v.actions {
		if a := action.custom; a != nil {
			if changed[a.serializer] {
				return true
			}
			for _, m := range serializerCall.FindAllStringSubmatch(a.code, -1) {
				if changed[m[2]] {
					return true
				}
			}
		}
	}
	return false
}

func callArgs(rest string) []string {
	args, _, ok := source.CutPython(rest, ')')
	if !ok {
		return nil
	}
	return source.PythonArgs(args)
}

func (a *actionSource) bind(ep *ir.Endpoint, fallback string, all map[string]*serializer) {
	outputs := map[string]*ir.Schema{}
	for _, m := range serializerCall.FindAllStringSubmatchIndex(a.code, -1) {
		name := a.body[m[4]:m[5]]
		if name == "get_serializer" {
			name = cmp.Or(a.serializer, fallback)
		}
		s := all[name]
		if s == nil {
			continue
		}
		var input, partial, many bool
		for _, arg := range callArgs(a.body[m[1]:]) {
			key, val, _ := source.CutPython(arg, '=')
			val = strings.TrimSpace(val)
			switch strings.TrimSpace(key) {
			case "data":
				input = requestData.MatchString(source.PythonCode(val))
			case "partial":
				partial = val == "True"
			case "many":
				many = val == "True"
			}
		}
		out := cloneSch(s.output)
		if many {
			out = &ir.Schema{Type: "array", Items: out}
		}
		if m[2] >= 0 {
			outputs[a.body[m[2]:m[3]]+".data"] = out
		} else if _, rest, ok := source.CutPython(a.body[m[1]:], ')'); ok && strings.HasPrefix(rest, ".data") {
			outputs[a.body[m[0]:len(a.body)-len(rest)]+".data"] = out
		}
		if input && methodAllowsBody(ep.Method) {
			in := cloneSch(s.input)
			if partial {
				in = partialInput(in)
			}
			if many {
				in = &ir.Schema{Type: "array", Items: in}
			}
			ep.RequestBody = in
		}
	}
	if ep.RequestBody == nil && methodAllowsBody(ep.Method) {
		for _, m := range requestData.FindAllStringIndex(a.code, -1) {
			if ep.RequestBody == nil {
				ep.RequestBody = &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
			}
			if key := requestKey.FindStringSubmatch(a.body[m[1]:]); key != nil {
				fields := ep.RequestBody.Properties
				if fields[key[2]] == nil || key[1] == "[" {
					fields[key[2]] = &ir.Schema{Type: "string", Required: key[1] == "["}
				}
				line := a.code[strings.LastIndexByte(a.code[:m[0]], '\n')+1 : m[0]]
				if assignment := requestAssignment.FindStringSubmatch(line); assignment != nil {
					outputs[assignment[1]] = &ir.Schema{Type: "string"}
				}
			}
		}
	}
	for _, m := range actionResponse.FindAllStringIndex(a.code, -1) {
		data, status := "", "200"
		for i, arg := range callArgs(a.body[m[1]:]) {
			key, val, kw := source.CutPython(arg, '=')
			if !kw {
				if i > 1 {
					continue
				}
				key, val = []string{"data", "status"}[i], arg
			}
			val = strings.TrimSpace(val)
			switch strings.TrimSpace(key) {
			case "data":
				data = val
			case "status":
				if match := actionStatus.FindStringSubmatch(val); match != nil {
					val = match[1]
				}
				status = httpstatus.Resolve(val)
			}
		}
		httpstatus.Set(ep, status, responseValue(data, outputs, 0))
	}
}

func responseValue(v string, outputs map[string]*ir.Schema, depth int) *ir.Schema {
	if v == "" || v == "None" {
		return nil
	}
	if s := outputs[v]; s != nil {
		return s
	}
	if depth > 32 {
		return &ir.Schema{Type: "any"}
	}
	switch {
	case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
		first, _, _ := source.CutPython(v[1:len(v)-1], ',')
		item := responseValue(strings.TrimSpace(first), outputs, depth+1)
		if item == nil {
			item = &ir.Schema{Type: "any"}
		}
		return &ir.Schema{Type: "array", Items: item}
	case strings.HasPrefix(v, "{") && strings.HasSuffix(v, "}"):
		obj := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
		for _, field := range source.PythonArgs(v[1 : len(v)-1]) {
			k, val, ok := source.CutPython(field, ':')
			k = strings.TrimSpace(k)
			if !ok || len(k) < 2 || (k[0] != '\'' && k[0] != '"') || k[0] != k[len(k)-1] {
				continue
			}
			if s := responseValue(strings.TrimSpace(val), outputs, depth+1); s != nil {
				obj.Properties[k[1:len(k)-1]] = s
			}
		}
		return obj
	case v == "True" || v == "False":
		return &ir.Schema{Type: "boolean"}
	case v[0] == '\'' || v[0] == '"':
		return &ir.Schema{Type: "string"}
	}
	if _, err := strconv.ParseInt(v, 10, 64); err == nil {
		return &ir.Schema{Type: "integer"}
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return &ir.Schema{Type: "number"}
	}
	return &ir.Schema{Type: "any"}
}
