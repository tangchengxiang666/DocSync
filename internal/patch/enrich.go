package patch

import (
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// enrichEndpoint returns a cloned Endpoint with missing descriptions filled in order:
// 1) existing code annotations/comments (already on ep)
// 2) existing doc descriptions from ExistingDoc (never wipe manual Apifox descriptions)
// 3) AI/user-supplied FieldDescriptions map (exact path, endpoint key, or bare field name)
func enrichEndpoint(ep ir.Endpoint, existing *ir.Endpoint, overrides map[string]string) ir.Endpoint {
	out := cloneEndpoint(ep.WithDocumentNames(existing).WithFormBindings(existing))
	epKey := endpointKey(out.Method, out.Path)

	if out.Summary == "" && existing != nil && existing.Summary != "" {
		out.Summary = existing.Summary
	}
	if out.Summary == "" && len(overrides) > 0 {
		if v := strings.TrimSpace(overrides[epKey]); v != "" {
			out.Summary = v
		}
	}

	// Parameters
	existingParams := map[string]string{}
	codeParamKeys := map[string]bool{}
	for _, p := range out.Parameters {
		codeParamKeys[p.Key()] = true
	}
	if existing != nil {
		for _, p := range existing.Parameters {
			if p.Description != "" {
				existingParams[p.Key()] = p.Description
			}
			// Preserve doc-only global/auth headers when syncing back to Apifox/OpenAPI.
			if p.In == "header" && !codeParamKeys[p.Key()] {
				out.Parameters = append(out.Parameters, ir.Parameter{
					Name:        p.Name,
					In:          p.In,
					Required:    p.Required,
					Description: p.Description,
					Schema:      cloneSchema(p.Schema, map[*ir.Schema]*ir.Schema{}),
				})
				codeParamKeys[p.Key()] = true
			}
		}
	}
	for i := range out.Parameters {
		p := &out.Parameters[i]
		if p.Description == "" {
			if d := existingParams[p.Key()]; d != "" {
				p.Description = d
			}
		}
		if p.Description == "" && len(overrides) > 0 {
			if d := lookupFieldOverride(overrides, p.In+"."+p.Name, p.Name); d != "" {
				p.Description = d
			}
		}
	}

	// RequestBody
	if out.RequestBody != nil {
		var exBody *ir.Schema
		if existing != nil {
			exBody = existing.RequestBody
		}
		enrichSchema(out.RequestBody, exBody, overrides, "requestBody", "", map[*ir.Schema]bool{})
	}

	// Responses
	for code, sch := range out.Responses {
		if sch == nil {
			continue
		}
		var exResp *ir.Schema
		if existing != nil && existing.Responses != nil {
			exResp = existing.Responses[code]
		}
		enrichSchema(sch, exResp, overrides, "response."+code, "", map[*ir.Schema]bool{})
	}
	return out
}

func enrichSchema(s, existing *ir.Schema, overrides map[string]string, path, fieldName string, visited map[*ir.Schema]bool) {
	if s == nil || visited[s] {
		return
	}
	visited[s] = true
	defer delete(visited, s)

	if s.Description == "" && existing != nil && existing.Description != "" {
		s.Description = existing.Description
	}
	if s.Description == "" && len(overrides) > 0 && fieldName != "" {
		if d := lookupFieldOverride(overrides, path, fieldName); d != "" {
			s.Description = d
		}
	}

	if s.Items != nil {
		var exItems *ir.Schema
		if existing != nil {
			exItems = existing.Items
		}
		enrichSchema(s.Items, exItems, overrides, path+"[]", "", visited)
	}
	if s.AdditionalProperties != nil {
		var values *ir.Schema
		if existing != nil {
			values = existing.AdditionalProperties
		}
		enrichSchema(s.AdditionalProperties, values, overrides, path+".*", "", visited)
	}
	if len(s.AnyOf) > 0 {
		for _, part := range s.AnyOf {
			// Alternatives may be reordered in the document. Match descriptions
			// by property name against the projection, never by branch position.
			enrichSchema(part, existing, overrides, path, "", visited)
		}
		return
	}
	for name, child := range s.Properties {
		var exChild *ir.Schema
		if existing != nil && existing.Properties != nil {
			exChild = existing.Properties[name]
		}
		enrichSchema(child, exChild, overrides, path+"."+name, name, visited)
	}
}

func lookupFieldOverride(overrides map[string]string, fullPath, fieldName string) string {
	if v := strings.TrimSpace(overrides[fullPath]); v != "" {
		return v
	}
	if v := strings.TrimSpace(overrides[fieldName]); v != "" {
		return v
	}
	return ""
}

func findExistingEndpoint(doc *ir.Contract, ep ir.Endpoint) *ir.Endpoint {
	if doc == nil {
		return nil
	}
	targetTmpl := diff.TemplatePath(ep.Path)
	for i := range doc.Endpoints {
		cand := &doc.Endpoints[i]
		if strings.EqualFold(cand.Method, ep.Method) && diff.TemplatePath(cand.Path) == targetTmpl {
			return cand
		}
	}
	return nil
}

func cloneEndpoint(ep ir.Endpoint) ir.Endpoint {
	out := ep
	if len(ep.Parameters) > 0 {
		out.Parameters = make([]ir.Parameter, len(ep.Parameters))
		for i, p := range ep.Parameters {
			cp := p
			cp.Schema = cloneSchema(p.Schema, map[*ir.Schema]*ir.Schema{})
			out.Parameters[i] = cp
		}
	}
	out.RequestBody = cloneSchema(ep.RequestBody, map[*ir.Schema]*ir.Schema{})
	if len(ep.Responses) > 0 {
		out.Responses = make(map[string]*ir.Schema, len(ep.Responses))
		for k, v := range ep.Responses {
			out.Responses[k] = cloneSchema(v, map[*ir.Schema]*ir.Schema{})
		}
	}
	return out
}

func cloneSchema(s *ir.Schema, seen map[*ir.Schema]*ir.Schema) *ir.Schema {
	if s == nil {
		return nil
	}
	if prev, ok := seen[s]; ok {
		return prev
	}
	cp := *s
	seen[s] = &cp
	if s.Items != nil {
		cp.Items = cloneSchema(s.Items, seen)
	}
	cp.AdditionalProperties = cloneSchema(s.AdditionalProperties, seen)
	if len(s.AnyOf) > 0 {
		cp.AnyOf = make([]*ir.Schema, len(s.AnyOf))
		for i, part := range s.AnyOf {
			cp.AnyOf[i] = cloneSchema(part, seen)
		}
	}
	if len(s.Properties) > 0 {
		cp.Properties = make(map[string]*ir.Schema, len(s.Properties))
		for k, v := range s.Properties {
			cp.Properties[k] = cloneSchema(v, seen)
		}
	}
	return &cp
}

// collectMissingDescriptions gathers field paths that still lack descriptions after enrichment.
func collectMissingDescriptions(ep ir.Endpoint, out map[string]bool) {
	for _, p := range ep.Parameters {
		if p.Description == "" {
			out[p.In+"."+p.Name] = true
		}
	}
	walkMissingSchema(ep.RequestBody, "requestBody", out, map[*ir.Schema]bool{})
	for code, sch := range ep.Responses {
		walkMissingSchema(sch, "response."+code, out, map[*ir.Schema]bool{})
	}
}

func walkMissingSchema(s *ir.Schema, path string, out map[string]bool, visited map[*ir.Schema]bool) {
	if s == nil || visited[s] {
		return
	}
	visited[s] = true
	defer delete(visited, s)
	if s.Items != nil {
		walkMissingSchema(s.Items, path+"[]", out, visited)
	}
	if s.AdditionalProperties != nil {
		walkMissingSchema(s.AdditionalProperties, path+".*", out, visited)
	}
	if len(s.AnyOf) > 0 {
		for _, part := range s.AnyOf {
			walkMissingSchema(part, path, out, visited)
		}
		return
	}
	for name, child := range s.Properties {
		if child == nil {
			continue
		}
		fp := path + "." + name
		if child.Description == "" {
			out[fp] = true
		}
		walkMissingSchema(child, fp, out, visited)
	}
}

func sortedMapKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
