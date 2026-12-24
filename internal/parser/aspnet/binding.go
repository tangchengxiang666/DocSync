package aspnet

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

type queryModel struct {
	fields           []ir.Parameter
	hasBindingSource bool
}

type queryModels map[string]*queryModel

var (
	reModelDecl = regexp.MustCompile(reClassDecl.String() + "|" + reRecordDecl.String())
	reQueryProp = regexp.MustCompile(`((?:\[[^\]]+\]\s*)*)\bpublic\s+(?:(?:required|virtual|override|new)\s+)*([\w.?\[\]<>]+)\s+(\w+)\s*\{\s*get\s*;\s*(?:set|init)\s*;`)
	reBinding   = regexp.MustCompile(`\bFrom(Query|Body|Route|Header|Form|Services|KeyedServices)\b(?:\s*\(\s*Name\s*=\s*"([^"]+)")?`)
	reRequired  = regexp.MustCompile(`\b(?:Required|BindRequired)\b`)
)

func (q queryModels) collectProperties(text string) {
	decls := reModelDecl.FindAllStringSubmatchIndex(text, -1)
	for i, d := range decls {
		n := 2
		if d[n] < 0 {
			n = 4
		}
		name := text[d[n]:d[n+1]]
		end := len(text)
		if i+1 < len(decls) {
			end = decls[i+1][0]
		}
		q[name] = &queryModel{}
		for _, m := range reQueryProp.FindAllStringSubmatch(text[d[1]:end], -1) {
			q.add(name, m[1], m[2], m[3])
		}
	}
}

func (q queryModels) add(model, attrs, typ, name string) {
	if strings.Contains(attrs, "BindNever") {
		return
	}
	if m := reBinding.FindStringSubmatch(attrs); m != nil {
		q[model].hasBindingSource = true
		if m[1] != "Query" {
			return
		}
		if m[2] != "" {
			name = m[2]
		}
	}
	q[model].fields = append(q[model].fields, queryParameter(attrs, typ, name))
}

func queryParameter(attrs, typ, name string) ir.Parameter {
	s := csTypeSchema(typ)
	s.Nullable = strings.HasSuffix(typ, "?")
	return ir.Parameter{Name: name, In: "query", Schema: s, Required: reRequired.MatchString(attrs)}
}

// parameterList starts at the opening parenthesis. Attributes may have their
// own arguments, including quoted commas or parentheses.
func parameterList(s string) (string, bool) {
	depth := 0
	quoted := false
	for i := 0; i < len(s); i++ {
		switch {
		case quoted && s[i] == '\\':
			i++
		case s[i] == '"':
			quoted = !quoted
		case quoted:
			continue
		case s[i] == '(':
			depth++
		case s[i] == ')':
			depth--
			if depth == 0 {
				return s[1:i], true
			}
		}
	}
	return "", false
}

func parameterParts(raw string) (attrs, typ, name string, hasDefault bool) {
	raw = strings.TrimSpace(raw)
	for strings.HasPrefix(raw, "[") {
		a, rest, ok := strings.Cut(raw, "]")
		if !ok {
			return
		}
		attrs += a + "]"
		raw = strings.TrimSpace(rest)
	}
	raw, _, hasDefault = strings.Cut(raw, "=")
	parts := strings.Fields(raw)
	if len(parts) >= 2 {
		typ, name = parts[len(parts)-2], parts[len(parts)-1]
	}
	return
}

func bindParameters(ep *ir.Endpoint, raw string, apiController bool, models map[string]*ir.Schema, queries queryModels) {
	for _, part := range splitTopLevelCommas(raw) {
		attrs, typ, name, _ := parameterParts(part)
		if name == "" {
			continue
		}
		key := cleanType(typ)
		source, alias := "", ""
		if m := reBinding.FindStringSubmatch(attrs); m != nil {
			source, alias = m[1], m[2]
			if alias != "" {
				name = alias
			}
		}
		model := queries[key]
		// Binding attributes on model properties suppress implicit body binding.
		if source == "" && apiController && model != nil && model.hasBindingSource {
			source = "Query"
		}
		switch source {
		case "Query":
			if model != nil {
				for _, field := range model.fields {
					if alias != "" {
						field.Name = alias + "." + field.Name
					}
					ep.Parameters = append(ep.Parameters, field)
				}
			} else {
				ep.Parameters = append(ep.Parameters, queryParameter(attrs, typ, name))
			}
		case "Route":
			ep.Parameters = mergePathParam(ep.Parameters, name, csTypeSchema(typ))
		case "Body":
			ep.RequestBody = typeToSchema(key, models)
		case "":
			// [ApiController] infers body binding for a known complex type.
			if apiController && models[key] != nil && ep.RequestBody == nil {
				ep.RequestBody = cloneSch(models[key])
			}
			for i, p := range ep.Parameters {
				if p.In == "path" && strings.EqualFold(p.Name, name) {
					if schema := csTypeSchema(typ); schema.Type != "object" {
						ep.Parameters[i].Schema = schema
					}
				}
			}
		}
	}
}
