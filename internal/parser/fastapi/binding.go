package fastapi

import (
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

type bodyField struct {
	name            string
	schema          *ir.Schema
	required, embed bool
}

// Only the whole signature tells us whether FastAPI wraps the request body.
func bindParameters(idx map[string]*pyClass, params []string, ep *ir.Endpoint) {
	var fields []bodyField
	for _, sig := range params {
		if field := bindParameter(idx, sig, ep); field != nil {
			fields = append(fields, *field)
		}
	}
	if len(fields) == 0 {
		return
	}
	if len(fields) == 1 && !fields[0].embed {
		ep.RequestBody = fields[0].schema
		ep.RequestBodyRequired = &fields[0].required
		return
	}
	body := &ir.Schema{Type: "object", Properties: make(map[string]*ir.Schema, len(fields))}
	required := false
	for _, field := range fields {
		field.schema.Required = field.required
		body.Properties[field.name] = field.schema
		required = required || field.required
	}
	ep.RequestBody = body
	ep.RequestBodyRequired = &required
}

var bindingCall = regexp.MustCompile(`\b(Body|Query|Path|Header|Depends)\s*\(`)

func keywordValue(args, key string) string {
	for _, part := range splitParamsAware(args) {
		k, v, ok := cutTopLevel(part, '=')
		if ok && strings.TrimSpace(k) == key {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}

func bindParameter(idx map[string]*pyClass, sig string, ep *ir.Endpoint) *bodyField {
	name, decl, annotated := strings.Cut(sig, ":")
	if !annotated {
		name, _, _ = cutTopLevel(sig, '=')
		decl = sig[len(name):]
	}
	name = strings.TrimSpace(name)
	typ := annotationType(decl)
	if name == "" {
		return nil
	}
	var source, args string
	if loc := bindingCall.FindStringSubmatchIndex(decl); loc != nil {
		source = decl[loc[2]:loc[3]]
		if source == "Depends" {
			return nil
		}
		if call, _ := readBalanced(decl, loc[1]-1); len(call) >= 2 && strings.HasSuffix(call, ")") {
			args = call[1 : len(call)-1]
		}
		if alias := keywordValue(args, "alias"); alias != "" {
			name = alias
		}
	}
	model := isPydanticModel(idx, typ)
	for _, skip := range []string{"Request", "Response", "BackgroundTasks", "WebSocket", "Session"} {
		if !model && strings.Contains(typ, skip) {
			return nil
		}
	}
	sch := modelSchema(idx, typ, map[string]bool{}, 0)
	if sch == nil {
		sch = primitive(typ)
	}
	_, rhs, assigned := cutTopLevel(decl, '=')
	rhs = strings.TrimSpace(rhs)
	required := !assigned || rhs == "..."
	if source != "" && (!assigned || bindingCall.MatchString(rhs)) {
		required = isPydanticFieldRequired(args)
	}
	switch {
	case source == "Header":
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "header", Schema: sch})
	case source == "Path" || (source == "" && strings.Contains(ep.Path, "{"+name+"}")):
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "path", Required: true, Schema: sch})
	case source == "Query" && model && sch.Type == "object":
		// Model binding uses each field's alias and default, independent of
		// whether Query() was written as metadata or as a parameter default.
		names := make([]string, 0, len(sch.Properties))
		for key := range sch.Properties {
			names = append(names, key)
		}
		sort.Strings(names)
		for _, key := range names {
			prop := sch.Properties[key]
			ep.Parameters = append(ep.Parameters, ir.Parameter{Name: key, In: "query", Required: prop.Required, Schema: prop})
		}
	case source == "Body" || (source == "" && model):
		return &bodyField{name, sch, required, keywordValue(args, "embed") == "True"}
	default:
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "query", Required: required, Schema: sch})
	}
	return nil
}
