package springboot

import (
	"maps"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Only plain model arguments and validation annotations allow implicit
// binding. In particular a principal or a request attribute is not a DTO.
func bindsModel(p ParamDecl) bool {

	for _, ann := range p.Anns {
		switch ann.Name {
		case "ModelAttribute":
			if strings.EqualFold(trimQuotes(ann.Args["binding"]), "false") {
				return false
			}
		case "Valid", "Validated", "Nullable", "NotNull", "Parameter", "NonNull":
		default:
			return false
		}
	}
	return true
}

func bindFormOrQuery(ep *ir.Endpoint, fields, parts map[string]*ir.Schema, consumes string) {
	media := strings.ToLower(consumes)
	multipart := strings.Contains(media, "multipart/form-data") || strings.Contains(media, "multipart_form_data")
	canHaveBody := ep.Method == "POST" || ep.Method == "PUT" || ep.Method == "PATCH"
	// A file parameter implies multipart even without an explicit consumes.
	// Keep track of ambiguous fields for comparison with query-based specs.
	multipart = multipart || len(parts) > 0
	if multipart && canHaveBody && ep.RequestBody == nil {
		kept := ep.Parameters[:0]
		for _, p := range ep.Parameters {
			if p.In != "query" || p.Schema == nil {
				kept = append(kept, p)
				continue
			}
			if parts == nil {
				parts = map[string]*ir.Schema{}
			}
			field := *p.Schema
			field.Required = p.Required
			field.Description = p.Description
			parts[p.Name] = &field
			ep.FormQueryNames = append(ep.FormQueryNames, p.Name)
		}
		ep.Parameters = kept
	}
	if len(fields) == 0 && len(parts) == 0 {
		return
	}
	form := media == "" || strings.Contains(media, "application/x-www-form-urlencoded") || strings.Contains(media, "application_form_urlencoded")
	if ep.RequestBody != nil || len(parts) == 0 && (!canHaveBody || !form && !multipart) {
		// Spring's WebDataBinder addresses nested bean properties by dotted
		// names. Keep collections, dictionaries and opaque objects intact.
		flat := map[string]*ir.Schema{}
		flattenQueryFields(flat, "", fields)
		for _, p := range ep.Parameters {
			if p.In == "query" {
				delete(flat, p.Name)
			}
		}
		ep.AppendQueryFields(flat)
		return
	}
	if fields == nil {
		fields = parts
	} else {
		maps.Copy(fields, parts)
	}
	ep.RequestContentType = "application/x-www-form-urlencoded"
	if multipart {
		ep.RequestContentType = "multipart/form-data"
	}
	ep.RequestBody = &ir.Schema{Type: "object", Properties: fields}
}

func flattenQueryFields(out map[string]*ir.Schema, prefix string, fields map[string]*ir.Schema) {
	for name, field := range fields {
		key := prefix + name
		if field != nil && field.Type == "object" && len(field.Properties) > 0 && field.AdditionalProperties == nil {
			flattenQueryFields(out, key+".", field.Properties)
		} else {
			out[key] = field
		}
	}
}
