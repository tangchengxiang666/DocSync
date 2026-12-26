package ir

import "maps"

// WithFormBindings honors a documented query binding when a Spring
// @RequestParam can come from either the multipart form or the URL.
// The original scan remains unchanged for later exports and comparisons.
func (ep Endpoint) WithFormBindings(doc *Endpoint) Endpoint {
	if doc == nil || len(ep.FormQueryNames) == 0 || ep.RequestBody == nil {
		return ep
	}
	query := map[string]bool{}
	for _, p := range doc.Parameters {
		if p.In == "query" {
			query[p.Name] = true
		}
	}
	var body *Schema
	for _, name := range ep.FormQueryNames {
		if !query[name] || doc.RequestBody != nil && doc.RequestBody.Properties[name] != nil {
			continue
		}
		prop := ep.RequestBody.Properties[name]
		if prop == nil {
			continue
		}
		if body == nil {
			copyBody := *ep.RequestBody
			copyBody.Properties = maps.Clone(ep.RequestBody.Properties)
			body = &copyBody
			ep.RequestBody = body
			ep.Parameters = ep.Parameters[:len(ep.Parameters):len(ep.Parameters)]
		}
		delete(body.Properties, name)
		ep.Parameters = append(ep.Parameters, Parameter{
			Name: name, In: "query", Required: prop.Required, Description: prop.Description, Schema: prop,
		})
	}
	return ep
}
