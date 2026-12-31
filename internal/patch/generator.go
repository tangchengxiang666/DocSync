package patch

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"gopkg.in/yaml.v3"
)

// Options configures patch generation.
type Options struct {
	Format                string
	Endpoints             []string
	Title                 string
	Version               string
	ExistingDoc           *ir.Contract
	FieldDescriptions     map[string]string
	TargetFolderPath      string
	MarkZombiesDeprecated bool
}

// PatchSummary describes generated patch metadata.
type PatchSummary struct {
	Endpoints           []string
	Count               int
	MissingDescriptions []string
	DeprecatedZombies   int
}

// Export builds a full OpenAPI 3.0.3 document from code without requiring a doc source.
func Export(code *ir.Contract, opts Options) ([]byte, *PatchSummary, error) {
	doc, sum, err := ExportDocument(code, opts)
	if err != nil {
		return nil, nil, err
	}
	format := opts.Format
	if format == "" {
		format = "json"
	}
	var out []byte
	switch format {
	case "json":
		out, err = json.MarshalIndent(doc, "", "  ")
	case "yaml", "yml":
		out, err = yaml.Marshal(doc)
	default:
		return nil, nil, fmt.Errorf("unknown format %q", format)
	}
	if err != nil {
		return nil, nil, err
	}
	return out, sum, nil
}

// ALL is a matcher in the IR, not an OpenAPI operation. Expand it only at
// the document boundary so drift checks can still match a single method.
var openAPIMethods = []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS", "TRACE"}

// ExportDocument builds the OpenAPI object for clients that consume structured data.
func ExportDocument(code *ir.Contract, opts Options) (map[string]any, *PatchSummary, error) {
	if code == nil {
		code = &ir.Contract{}
	}
	filter := exportEndpointFilter(opts.Endpoints)
	var selected []ir.Endpoint
	seen := map[string]bool{}
	add := func(ep ir.Endpoint, includeAll bool) {
		key := endpointKey(ep.Method, ep.Path)
		if seen[key] || filter != nil && !includeAll && !filter.exact[key] && !filter.matchTemplate(ep.Method, ep.Path) {
			return
		}
		seen[key] = true
		selected = append(selected, ep)
	}
	// Prefer handlers for a specific method regardless of source order.
	for _, ep := range code.Endpoints {
		if !strings.EqualFold(ep.Method, "ALL") {
			add(ep, filter.matchTemplate("ALL", ep.Path))
		}
	}
	for _, ep := range code.Endpoints {
		if !strings.EqualFold(ep.Method, "ALL") {
			continue
		}
		all := filter.matchTemplate("ALL", ep.Path)
		for _, m := range openAPIMethods {
			ep.Method = m
			add(ep, all)
		}
	}
	sort.Slice(selected, func(i, j int) bool {
		if selected[i].Path != selected[j].Path {
			return selected[i].Path < selected[j].Path
		}
		return selected[i].Method < selected[j].Method
	})
	if len(opts.Endpoints) > 0 && len(selected) == 0 {
		return nil, nil, fmt.Errorf("no endpoints matched filter %v", opts.Endpoints)
	}
	title := opts.Title
	if title == "" {
		title = "DocSync Export"
	}
	version := opts.Version
	if version == "" {
		version = "1.0.0"
	}
	paths := map[string]any{}
	componentsSchemas := map[string]map[string]any{}
	var keys []string
	missingDescs := map[string]bool{}
	for _, ep := range selected {
		ep = enrichEndpoint(ep, findExistingEndpoint(opts.ExistingDoc, ep), opts.FieldDescriptions)
		collectMissingDescriptions(ep, missingDescs)
		key := endpointKey(ep.Method, ep.Path)
		keys = append(keys, key)
		writeEndpointOperation(paths, ep, componentsSchemas, opts, false)
	}
	doc := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":   title,
			"version": version,
		},
		"paths": paths,
	}
	attachComponents(doc, selected, componentsSchemas)
	sum := &PatchSummary{
		Endpoints:           keys,
		Count:               len(keys),
		MissingDescriptions: sortedMapKeys(missingDescs),
	}
	return doc, sum, nil
}

type exportFilter struct {
	exact    map[string]bool
	template []struct{ method, tmpl string }
}

func exportEndpointFilter(endpoints []string) *exportFilter {
	if len(endpoints) == 0 {
		return nil
	}
	f := &exportFilter{exact: map[string]bool{}}
	for _, e := range endpoints {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		parts := strings.Fields(e)
		if len(parts) < 2 {
			f.exact[e] = true
			continue
		}
		method := strings.ToUpper(parts[0])
		path := strings.Join(parts[1:], " ")
		key := endpointKey(method, path)
		f.exact[key] = true
		f.template = append(f.template, struct{ method, tmpl string }{method, diff.TemplatePath(ir.DocumentPath(path))})
	}
	return f
}

func (f *exportFilter) matchTemplate(method, path string) bool {
	if f == nil {
		return false
	}
	tmpl := diff.TemplatePath(path)
	method = strings.ToUpper(method)
	for _, t := range f.template {
		if t.method == method && t.tmpl == tmpl {
			return true
		}
	}
	return false
}

// Generate builds a minimal OpenAPI 3.0.3 patch for drifted endpoints.
func Generate(code *ir.Contract, report *diff.Report, opts Options) ([]byte, *PatchSummary, error) {
	if code == nil {
		code = &ir.Contract{}
	}
	if report == nil {
		report = &diff.Report{}
	}
	format := opts.Format
	if format == "" {
		format = "json"
	}
	filter := endpointFilter(opts.Endpoints)

	codeMap := map[string]ir.Endpoint{}
	allRoutes := map[string]ir.Endpoint{}
	for _, ep := range code.Endpoints {
		key := endpointKey(ep.Method, ep.Path)
		if _, seen := codeMap[key]; !seen {
			codeMap[key] = ep
		}
		if ep.Method == "ALL" {
			tmpl := diff.TemplatePath(ep.Path)
			if _, seen := allRoutes[tmpl]; !seen {
				allRoutes[tmpl] = ep
			}
		}
	}

	seen := map[string]bool{}
	var selected []ir.Endpoint
	var zombieSelected []ir.Endpoint
	for _, ed := range report.Endpoints {
		key := endpointKey(ed.Method, ed.Path)
		if ed.Severity == diff.SeverityZombie {
			if !opts.MarkZombiesDeprecated {
				continue
			}
			if filter != nil && !filter[key] {
				continue
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			ep := ir.Endpoint{Method: ed.Method, Path: ed.Path, Responses: map[string]*ir.Schema{"200": nil}}
			if existing := findExistingEndpoint(opts.ExistingDoc, ep); existing != nil {
				ep = cloneEndpoint(*existing)
			}
			zombieSelected = append(zombieSelected, ep)
			continue
		}
		if len(ed.Items) == 0 {
			continue
		}
		if filter != nil && !filter[key] {
			continue
		}
		if seen[key] {
			continue
		}
		ep, ok := codeMap[key]
		if !ok {
			// Compare reports a wildcard handler under the concrete documented method.
			ep, ok = allRoutes[diff.TemplatePath(ed.Path)]
			if !ok {
				continue
			}
			ep.Method = ed.Method
			if ep.Path != ed.Path {
				ep = withDocumentPath(ep, ed.Path)
			}
		}
		seen[key] = true
		selected = append(selected, ep)
	}

	sort.Slice(selected, func(i, j int) bool {
		if selected[i].Path != selected[j].Path {
			return selected[i].Path < selected[j].Path
		}
		return selected[i].Method < selected[j].Method
	})

	title := opts.Title
	if title == "" {
		title = "DocSync Patch"
	}
	version := opts.Version
	if version == "" {
		version = "1.0.0"
	}

	paths := map[string]any{}
	componentsSchemas := map[string]map[string]any{}
	var keys []string
	missingDescs := map[string]bool{}
	for _, ep := range selected {
		ep = enrichEndpoint(ep, findExistingEndpoint(opts.ExistingDoc, ep), opts.FieldDescriptions)
		collectMissingDescriptions(ep, missingDescs)
		key := endpointKey(ep.Method, ep.Path)
		keys = append(keys, key)
		writeEndpointOperation(paths, ep, componentsSchemas, opts, false)
	}
	deprecatedCount := 0
	for _, ep := range zombieSelected {
		key := endpointKey(ep.Method, ep.Path)
		keys = append(keys, key)
		writeEndpointOperation(paths, ep, componentsSchemas, opts, true)
		deprecatedCount++
	}

	doc := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":   title,
			"version": version,
		},
		"paths": paths,
	}
	attachComponents(doc, selected, componentsSchemas)

	var out []byte
	var err error
	switch format {
	case "json":
		out, err = json.MarshalIndent(doc, "", "  ")
	case "yaml", "yml":
		out, err = yaml.Marshal(doc)
	default:
		return nil, nil, fmt.Errorf("unknown format %q", format)
	}
	if err != nil {
		return nil, nil, err
	}
	sum := &PatchSummary{
		Endpoints:           keys,
		Count:               len(keys),
		MissingDescriptions: sortedMapKeys(missingDescs),
		DeprecatedZombies:   deprecatedCount,
	}
	return out, sum, nil
}

// withDocumentPath keeps the path key and its parameter names consistent when
// the same route template uses different placeholder names in the document.
func withDocumentPath(ep ir.Endpoint, path string) ir.Endpoint {
	oldNames, newNames := ir.PathParamNames(ep.Path), ir.PathParamNames(path)
	if len(oldNames) != len(newNames) {
		return ep
	}
	ep.Path = path
	ep.Parameters = append([]ir.Parameter(nil), ep.Parameters...)
	for i, p := range ep.Parameters {
		if p.In == "path" {
			for j, name := range oldNames {
				if name == p.Name {
					ep.Parameters[i].Name = newNames[j]
					break
				}
			}
		}
	}
	return ep
}

func attachComponents(doc map[string]any, selected []ir.Endpoint, schemas map[string]map[string]any) {
	components := map[string]any{}
	if len(schemas) > 0 {
		components["schemas"] = schemas
	}
	schemes := map[string]any{}
	paths := doc["paths"].(map[string]any)
	for _, ep := range selected {
		if len(ep.Security) == 0 {
			continue
		}
		requirements := map[string][]string{}
		optional := true
		for _, key := range ep.Security {
			base := sanitizeSchemaName(key.ID)
			if base == "" {
				base = key.Definition.Type
			}
			name := base
			for n := 2; schemes[name] != nil; n++ {
				if reflect.DeepEqual(schemes[name], key.Definition) {
					break
				}
				name = fmt.Sprintf("%s_%d", base, n)
			}
			schemes[name] = key.Definition
			if _, ok := requirements[name]; !ok {
				requirements[name] = []string{}
			}
			for _, scope := range key.Scopes {
				if !slices.Contains(requirements[name], scope) {
					requirements[name] = append(requirements[name], scope)
				}
			}
			optional = optional && key.Optional
		}
		security := []map[string][]string{requirements}
		if optional {
			security = append(security, map[string][]string{})
		}
		item := paths[ep.Path].(map[string]any)
		if op, ok := item[strings.ToLower(ep.Method)].(map[string]any); ok {
			op["security"] = security
		}
	}
	if len(schemes) > 0 {
		components["securitySchemes"] = schemes
	}
	if len(components) > 0 {
		doc["components"] = components
	}
}

func writeEndpointOperation(paths map[string]any, ep ir.Endpoint, componentsSchemas map[string]map[string]any, opts Options, deprecated bool) {
	pathItem, ok := paths[ep.Path].(map[string]any)
	if !ok {
		pathItem = map[string]any{}
		paths[ep.Path] = pathItem
	}
	op := map[string]any{}
	if deprecated {
		op["deprecated"] = true
	}
	if ep.RouteApproximate {
		op["x-docsync-approximate-route"] = true
	}
	if ep.Summary != "" {
		op["summary"] = ep.Summary
	}
	if fp := strings.Trim(strings.TrimSpace(opts.TargetFolderPath), "/"); fp != "" {
		op["x-apifox-folder"] = fp
	}
	if len(ep.Parameters) > 0 {
		op["parameters"] = paramsToOAS(ep.Parameters, componentsSchemas)
	}
	if ep.RequestBody != nil {
		ct := cmp.Or(ep.RequestContentType, "application/json")
		op["requestBody"] = map[string]any{
			"required": ep.RequestBodyRequired == nil || *ep.RequestBodyRequired,
			"content": map[string]any{
				ct: map[string]any{"schema": schemaToOAS(ep.RequestBody, nil, componentsSchemas)},
			},
		}
	}
	resp := map[string]any{}
	for code, sch := range ep.Responses {
		status, _ := strconv.Atoi(code)
		description := http.StatusText(status)
		if description == "" {
			description = "Response"
		}
		response := map[string]any{"description": description}
		if sch != nil {
			ct := cmp.Or(ep.ResponseContentTypes[code], "application/json")
			response["content"] = map[string]any{
				ct: map[string]any{"schema": schemaToOAS(sch, nil, componentsSchemas)},
			}
		}
		resp[code] = response
	}
	if len(resp) == 0 {
		resp["200"] = map[string]any{"description": "OK"}
	}
	op["responses"] = resp
	if strings.EqualFold(ep.Method, "ALL") {
		for _, method := range openAPIMethods {
			m := strings.ToLower(method)
			if _, exists := pathItem[m]; !exists {
				pathItem[m] = op
			}
		}
		return
	}
	pathItem[strings.ToLower(ep.Method)] = op
}

func endpointKey(method, path string) string {
	return strings.ToUpper(method) + " " + ir.DocumentPath(path)
}

func endpointFilter(endpoints []string) map[string]bool {
	if len(endpoints) == 0 {
		return nil
	}
	m := map[string]bool{}
	for _, e := range endpoints {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		parts := strings.Fields(e)
		if len(parts) < 2 {
			m[e] = true
			continue
		}
		m[endpointKey(parts[0], strings.Join(parts[1:], " "))] = true
	}
	return m
}

// InlineParameters describes path, query and header parameters without external references.
func InlineParameters(params []ir.Parameter) []any {
	return paramsToOAS(params, nil)
}

// InlineSchema expands nested DTOs in place for standalone endpoint descriptions.
func InlineSchema(schema *ir.Schema) map[string]any {
	return schemaToOAS(schema, nil, nil)
}

func paramsToOAS(params []ir.Parameter, components map[string]map[string]any) []any {
	out := make([]any, 0, len(params))
	for _, p := range params {
		pm := map[string]any{
			"name":     p.Name,
			"in":       p.In,
			"required": p.Required,
		}
		if p.Style != "" {
			pm["style"] = p.Style
			if p.Style == "deepObject" {
				pm["explode"] = true
			}
		}
		if p.Description != "" {
			pm["description"] = p.Description
		}
		if p.Schema != nil {
			pm["schema"] = schemaToOAS(p.Schema, nil, components)
		} else {
			pm["schema"] = map[string]any{"type": "string"}
		}
		out = append(out, pm)
	}
	return out
}

func schemaToOAS(s *ir.Schema, visited map[*ir.Schema]bool, components map[string]map[string]any) map[string]any {
	if visited == nil {
		visited = map[*ir.Schema]bool{}
	}
	if s == nil {
		return map[string]any{"type": "object"}
	}
	if s.Type == "object" && s.Name != "" && components != nil {
		refName := sanitizeSchemaName(s.Name)
		// A cycle ends in a named stub. Refer back only when its component
		// is already being built, never create a dangling reference.
		if refName != "" && (len(s.Properties) > 0 || components[refName] != nil) {
			if visited[s] {
				return map[string]any{"$ref": "#/components/schemas/" + refName}
			}
			if _, exists := components[refName]; !exists {
				components[refName] = map[string]any{"type": "object"}
				visited[s] = true
				built := buildObjectSchema(s, visited, components)
				delete(visited, s)
				components[refName] = built
			}
			return map[string]any{"$ref": "#/components/schemas/" + refName}
		}
	}
	if visited[s] {
		return map[string]any{"type": "object"}
	}
	visited[s] = true
	defer delete(visited, s)

	if len(s.AnyOf) > 0 {
		parts := make([]any, 0, len(s.AnyOf))
		for _, part := range s.AnyOf {
			parts = append(parts, schemaToOAS(part, visited, components))
		}
		m := map[string]any{"anyOf": parts}
		if s.Default != nil {
			m["default"] = s.Default
		}
		if s.Description != "" {
			m["description"] = s.Description
		}
		if s.Type != "any" && s.Type != "" {
			m["type"] = s.Type
		}
		if s.Nullable {
			m["nullable"] = true
		}
		return m
	}
	if s.Type == "any" {
		return map[string]any{}
	}

	m := map[string]any{}
	if s.Default != nil {
		m["default"] = s.Default
	}
	if components == nil && s.Name != "" {
		m["x-schema-name"] = s.Name
	}
	if s.Type != "" {
		m["type"] = s.Type
	}
	if s.Format != "" {
		m["format"] = s.Format
	}
	if s.Description != "" {
		m["description"] = s.Description
		if !strings.Contains(s.Description, "\n") && len([]rune(s.Description)) <= 24 {
			m["title"] = s.Description
		}
	}
	if s.Example != "" {
		m["example"] = s.Example
	}
	if len(s.Enum) > 0 {
		enums := make([]any, len(s.Enum))
		for i, v := range s.Enum {
			enums[i] = v
		}
		m["enum"] = enums
	}
	if len(s.IntegerEnum) > 0 {
		enums := make([]any, len(s.IntegerEnum))
		for i, v := range s.IntegerEnum {
			enums[i] = v
		}
		m["enum"] = enums
	}
	if s.MinLength != nil {
		m["minLength"] = *s.MinLength
	}
	if s.MaxLength != nil {
		m["maxLength"] = *s.MaxLength
	}
	if s.Minimum != nil {
		m["minimum"] = *s.Minimum
	}
	if s.Maximum != nil {
		m["maximum"] = *s.Maximum
	}
	if s.Pattern != "" {
		m["pattern"] = s.Pattern
	}
	if s.Nullable {
		m["nullable"] = true
	}
	if s.Type == "array" {
		m["type"] = "array"
		if s.MinItems != nil {
			m["minItems"] = *s.MinItems
		}
		if s.MaxItems != nil {
			m["maxItems"] = *s.MaxItems
		}
		if s.Items != nil {
			m["items"] = schemaToOAS(s.Items, visited, components)
		} else {
			m["items"] = map[string]any{}
		}
	}
	if s.AdditionalProperties != nil && len(s.Properties) == 0 {
		m["additionalProperties"] = schemaToOAS(s.AdditionalProperties, visited, components)
	}
	if len(s.Properties) > 0 {
		obj := buildObjectSchema(s, visited, components)
		for k, v := range obj {
			m[k] = v
		}
	}
	if len(m) == 0 {
		return map[string]any{}
	}
	return m
}

func buildObjectSchema(s *ir.Schema, visited map[*ir.Schema]bool, components map[string]map[string]any) map[string]any {
	m := map[string]any{"type": "object"}
	if s.AdditionalProperties != nil {
		m["additionalProperties"] = schemaToOAS(s.AdditionalProperties, visited, components)
	}
	if s.Description != "" {
		m["description"] = s.Description
		if !strings.Contains(s.Description, "\n") && len([]rune(s.Description)) <= 24 {
			m["title"] = s.Description
		}
	}
	if s.Example != "" {
		m["example"] = s.Example
	}
	if len(s.Enum) > 0 {
		enums := make([]any, len(s.Enum))
		for i, v := range s.Enum {
			enums[i] = v
		}
		m["enum"] = enums
	}
	if s.MinLength != nil {
		m["minLength"] = *s.MinLength
	}
	if s.MaxLength != nil {
		m["maxLength"] = *s.MaxLength
	}
	if s.Minimum != nil {
		m["minimum"] = *s.Minimum
	}
	if s.Maximum != nil {
		m["maximum"] = *s.Maximum
	}
	if s.Pattern != "" {
		m["pattern"] = s.Pattern
	}
	if s.Nullable {
		m["nullable"] = true
	}
	props := map[string]any{}
	var required []string
	for name, child := range s.Properties {
		field := schemaToOAS(child, visited, components)
		if child != nil && child.ReadOnly {
			// OpenAPI 3.0 ignores siblings of a reference.
			if _, ref := field["$ref"]; ref {
				field = map[string]any{"allOf": []any{field}}
			}
			field["readOnly"] = true
		}
		props[name] = field
		if child != nil && child.Required {
			required = append(required, name)
		}
	}
	m["properties"] = props
	if len(required) > 0 {
		sort.Strings(required)
		req := make([]any, len(required))
		for i, r := range required {
			req[i] = r
		}
		m["required"] = req
	}
	return m
}

func sanitizeSchemaName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
