package springboot

import (
	"maps"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Only plain model arguments and validation annotations allow implicit
// binding. In particular a principal or a request attribute is not a DTO.
func bindsModel(p ParamDecl, method string) bool {
	explicit := false
	for _, ann := range p.Anns {
		switch ann.Name {
		case "ModelAttribute":
			if strings.EqualFold(trimQuotes(ann.Args["binding"]), "false") {
				return false
			}
			explicit = true
		case "Valid", "Validated", "Nullable", "NotNull", "Parameter", "NonNull":
		default:
			return false
		}
	}
	return explicit || method == "GET" || method == "HEAD" || method == "POST"
}

func bindFormOrQuery(ep *ir.Endpoint, fields, parts map[string]*ir.Schema, consumes string) {
	media := strings.ToLower(consumes)
	multipart := strings.Contains(media, "multipart/form-data") || strings.Contains(media, "multipart_form_data")
	canHaveBody := ep.Method == "POST" || ep.Method == "PUT" || ep.Method == "PATCH"
	// @RequestParam accepts both query and form data. Prefer parts only
	// when the mapping explicitly declares multipart consumption.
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
		}
		ep.Parameters = kept
	}
	if len(fields) == 0 && len(parts) == 0 {
		return
	}
	multipart = multipart || len(parts) > 0
	form := media == "" || strings.Contains(media, "application/x-www-form-urlencoded") || strings.Contains(media, "application_form_urlencoded")
	if ep.RequestBody != nil || len(parts) == 0 && (!canHaveBody || !form && !multipart) {
		// Explicitly bound parameters win when a model declares the same key.
		for _, p := range ep.Parameters {
			if p.In == "query" {
				delete(fields, p.Name)
			}
		}
		ep.AppendQueryFields(fields)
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
