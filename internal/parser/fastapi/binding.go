package fastapi

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

type bodyField struct {
	name, source    string
	schema          *ir.Schema
	required, embed bool
}

// Only the whole signature tells us whether FastAPI wraps the request body.
func bindParameters(idx map[string]*pyClass, params, modelDeps []string, ep *ir.Endpoint) {
	var fields []bodyField
	for _, sig := range params {
		if field := bindParameter(idx, sig, ep); field != nil {
			fields = append(fields, *field)
			switch field.source {
			case "File":
				ep.RequestContentType = "multipart/form-data"
			case "Form":
				if ep.RequestContentType == "" {
					ep.RequestContentType = "application/x-www-form-urlencoded"
				}
			}
		}
	}
	for _, name := range modelDeps {
		fields = append(fields, bindModelDependency(idx, name, ep)...)
	}
	// Multiple dependencies can expose the same external parameter.
	if len(ep.Parameters) > 1 {
		seen := map[string]bool{}
		unique := ep.Parameters[:0]
		for _, p := range ep.Parameters {
			if key := p.Key(); !seen[key] {
				seen[key] = true
				unique = append(unique, p)
			}
		}
		ep.Parameters = unique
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

var bindingCall = regexp.MustCompile(`\b(Body|Query|Path|Header|Cookie|Form|File|Depends|Security)\s*\(`)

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
		if source == "Depends" || source == "Security" {
			return nil
		}
		if call, _ := readBalanced(decl, loc[1]-1); len(call) >= 2 && strings.HasSuffix(call, ")") {
			args = call[1 : len(call)-1]
		}
		if alias := keywordValue(args, "alias"); alias != "" {
			name = alias
		} else if source == "Header" && keywordValue(args, "convert_underscores") != "False" {
			name = strings.ReplaceAll(name, "_", "-")
		}
	}
	model := isPydanticModel(idx, typ)
	if source == "" && isUpload(typ) {
		source = "File"
	}
	for _, skip := range []string{"Request", "Response", "BackgroundTasks", "WebSocket", "Session"} {
		if !model && strings.Contains(typ, skip) {
			return nil
		}
	}
	sch := modelSchema(idx, typ, map[string]bool{}, 0, inputModel)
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
	case source == "Header" || source == "Cookie":
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: strings.ToLower(source), Required: required, Schema: sch})
	case source == "Form" || source == "File":
		if source == "File" {
			leaf := sch
			for leaf.Items != nil {
				leaf = leaf.Items
			}
			leaf.Type, leaf.Format = "string", "binary"
		}
		// FastAPI flattens a single form model, but wraps scalar form fields and files.
		return &bodyField{name: name, source: source, schema: sch, required: required, embed: !model || sch.Type != "object" || keywordValue(args, "embed") == "True"}
	case source == "Path" || (source == "" && strings.Contains(ep.Path, "{"+name+"}")):
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "path", Required: true, Schema: sch})
	case source == "Query" && model && sch.Type == "object":
		// Model binding uses each field's alias and default, independent of
		// whether Query() was written as metadata or as a parameter default.
		ep.AppendQueryFields(sch.Properties)
	case source == "Body" || (source == "" && (model || complexBody(sch))):
		return &bodyField{name: name, schema: sch, required: required, embed: keywordValue(args, "embed") == "True"}
	default:
		ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "query", Required: required, Schema: sch})
	}
	return nil
}

func complexBody(s *ir.Schema) bool {
	if s.Type == "object" || s.Type == "array" {
		return true
	}
	for _, part := range s.AnyOf {
		if complexBody(part) {
			return true
		}
	}
	return false
}

// Depends(Model) exposes the generated Python constructor. Unlike Query(Model),
// it uses a valid constructor alias first and binds non-scalar arguments as bodies.
func bindModelDependency(idx map[string]*pyClass, name string, ep *ir.Endpoint) []bodyField {
	var fields []bodyField
	for _, f := range idx[name].fields {
		if f.computed {
			continue
		}
		key := f.alias
		if !validKeyword.MatchString(key) {
			key = f.validation
		}
		if !validKeyword.MatchString(key) {
			key = f.name
		}
		s := modelSchema(idx, f.typ, map[string]bool{}, 0, inputModel)
		if s == nil {
			s = primitive(f.typ)
		}
		s.Default = f.defaultValue
		if strings.Contains(ep.Path, "{"+key+"}") {
			ep.Parameters = append(ep.Parameters, ir.Parameter{Name: key, In: "path", Required: true, Schema: s})
		} else if complexBody(s) {
			fields = append(fields, bodyField{name: key, schema: s, required: f.required})
		} else {
			ep.Parameters = append(ep.Parameters, ir.Parameter{Name: key, In: "query", Required: f.required, Schema: s})
		}
	}
	return fields
}

func isUpload(typ string) bool {
	name := baseModelName(strings.ReplaceAll(typ, "typing.", ""))
	return name == "UploadFile" || strings.HasSuffix(name, ".UploadFile")
}
