package aspnet

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

type queryModel struct {
	fields, formFields []ir.Parameter
	hasBindingSource   bool
}

type bindingIndex struct {
	models      map[string]*queryModel
	enums       map[string]enumInfo
	stringEnums bool
}

func newBindingIndex() *bindingIndex {
	return &bindingIndex{models: map[string]*queryModel{}, enums: map[string]enumInfo{}}
}

var (
	reModelDecl = regexp.MustCompile(reClassDecl.String() + "|" + reRecordDecl.String())
	reQueryProp = regexp.MustCompile(`((?:\[[^\]]+\]\s*)*)\bpublic\s+(?:(?:required|virtual|override|new)\s+)*([\w.?\[\]<>]+)\s+(\w+)\s*\{\s*get\s*;\s*(?:set|init)\s*;`)
	reBinding   = regexp.MustCompile(`\bFrom(Query|Body|Route|Header|Form|Services|KeyedServices)\b(?:\s*\(\s*Name\s*=\s*"([^"]+)")?`)
	reRequired  = regexp.MustCompile(`\b(?:Required|BindRequired)\b`)
)

func (q *bindingIndex) collectProperties(text string) {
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
		q.models[name] = &queryModel{}
		for _, m := range reQueryProp.FindAllStringSubmatch(text[d[1]:end], -1) {
			q.add(name, m[1], m[2], m[3])
		}
	}
}

func (q *bindingIndex) add(model, attrs, typ, name string) {
	if strings.Contains(attrs, "BindNever") {
		return
	}
	source := ""
	if m := reBinding.FindStringSubmatch(attrs); m != nil {
		q.models[model].hasBindingSource = true
		source = m[1]
		if m[2] != "" {
			name = m[2]
		}
	}
	field := q.boundParameter(attrs, typ, name, "query")
	if source == "" || source == "Query" {
		q.models[model].fields = append(q.models[model].fields, field)
	}
	if source == "" || source == "Form" {
		q.models[model].formFields = append(q.models[model].formFields, field)
	}
}

func (q *bindingIndex) boundParameter(attrs, typ, name, in string) ir.Parameter {
	s := q.wireType(typ, false, "")
	s.Nullable = strings.HasSuffix(typ, "?")
	return ir.Parameter{Name: name, In: in, Schema: s, Required: reRequired.MatchString(attrs)}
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

func bindParameters(ep *ir.Endpoint, raw string, apiController bool, models map[string]*ir.Schema, queries *bindingIndex) {
	var form []ir.Parameter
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
		model := queries.models[key]
		if source == "" && strings.Contains(typ, "IFormFile") && isFileSchema(queries.wireType(typ, false, "")) {
			source = "Form"
		}
		// Binding attributes on model properties suppress implicit body binding.
		if source == "" && apiController && model != nil && model.hasBindingSource {
			source = "Query"
		}
		switch source {
		case "Query", "Form", "Header":
			in := strings.ToLower(source)
			if source == "Header" || model == nil {
				field := queries.boundParameter(attrs, typ, name, in)
				if source == "Form" {
					form = append(form, field)
				} else {
					ep.Parameters = append(ep.Parameters, field)
				}
				continue
			}
			fields, dest := model.fields, &ep.Parameters
			if source == "Form" {
				fields, dest = model.formFields, &form
			}
			for _, field := range fields {
				if alias != "" {
					field.Name = alias + "." + field.Name
				}
				*dest = append(*dest, field)
			}
		case "Route":
			ep.Parameters = mergePathParam(ep.Parameters, name, queries.wireType(typ, false, ""))
		case "Body":
			ep.RequestBody = queries.bodySchema(typ, models)
		case "":
			pathBound := false
			for i, p := range ep.Parameters {
				if p.In == "path" && strings.EqualFold(p.Name, name) {
					pathBound = true
					if schema := queries.wireType(typ, false, ""); schema.Type != "object" {
						ep.Parameters[i].Schema = schema
					}
				}
			}
			if !apiController || pathBound {
				continue
			}
			if model != nil || csTypeSchema(typ).Type == "array" {
				if ep.RequestBody == nil {
					ep.RequestBody = queries.bodySchema(typ, models)
				}
				continue
			}
			field := queries.boundParameter(attrs, typ, name, "query")
			// Complex inputs, services and framework-provided objects
			// (e.g. CancellationToken) do not imply query parameters.
			switch field.Schema.Type {
			case "integer", "string", "number", "boolean":
				ep.Parameters = append(ep.Parameters, field)
			}
		}
	}

	if len(form) == 0 || ep.RequestBody != nil {
		return
	}
	ep.RequestContentType = "application/x-www-form-urlencoded"
	fields := make(map[string]*ir.Schema, len(form))
	for _, p := range form {
		field := *p.Schema
		field.Required = p.Required
		fields[p.Name] = &field
		if isFileSchema(&field) {
			ep.RequestContentType = "multipart/form-data"
		}
	}
	ep.RequestBody = &ir.Schema{Type: "object", Properties: fields}
}

func isFileSchema(s *ir.Schema) bool {
	return s != nil && (s.Format == "binary" || s.Type == "array" && isFileSchema(s.Items))
}
