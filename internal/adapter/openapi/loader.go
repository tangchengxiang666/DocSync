package openapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"gopkg.in/yaml.v3"
)

type Loader struct {
	path string
	raw  map[string]any
}

func NewLoader(path string) *Loader {
	return &Loader{path: path}
}

func normalizeYAML(v any) any {
	switch x := v.(type) {
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = normalizeYAML(val)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeYAML(val)
		}
		return out
	case []any:
		for i := range x {
			x[i] = normalizeYAML(x[i])
		}
		return x
	default:
		return v
	}
}

func (l *Loader) Load() (*ir.Contract, error) {
	data, err := os.ReadFile(l.path)
	if err != nil {
		return nil, fmt.Errorf("read spec: %w", err)
	}
	ext := strings.ToLower(filepath.Ext(l.path))
	switch ext {
	case ".yaml", ".yml":
		return LoadBytes(data, false)
	case ".json":
		return LoadBytes(data, true)
	case "":
		trimmed := bytes.TrimSpace(data)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			return LoadBytes(data, true)
		}
		return LoadBytes(data, false)
	default:
		return nil, fmt.Errorf("unsupported spec format %q", ext)
	}
}

// LoadBytes parses OpenAPI JSON or YAML bytes into a Contract.
func LoadBytes(data []byte, isJSON bool) (*ir.Contract, error) {
	l := &Loader{}
	var doc map[string]any
	var err error
	if isJSON {
		err = json.Unmarshal(data, &doc)
		if err != nil {
			return nil, fmt.Errorf("parse json: %w", err)
		}
	} else {
		if err := yaml.Unmarshal(data, &doc); err != nil {
			if err2 := json.Unmarshal(data, &doc); err2 != nil {
				return nil, fmt.Errorf("parse yaml/json: %w", err)
			}
		}
	}
	if doc == nil {
		return nil, fmt.Errorf("empty OpenAPI document")
	}
	norm := normalizeYAML(doc)
	doc, _ = norm.(map[string]any)
	oaVer := yamlScalarVersion(doc["openapi"])
	swVer := yamlScalarVersion(doc["swagger"])
	if oaVer == "" && swVer == "" {
		return nil, fmt.Errorf("not a valid OpenAPI/Swagger document: missing \"openapi\" or \"swagger\" version field")
	}
	isSwagger2 := false
	if swVer != "" {
		if swVer != "2.0" && swVer != "2" {
			return nil, fmt.Errorf("unsupported Swagger version %q (supported: 2.0)", swVer)
		}
		swVer = "2.0"
		isSwagger2 = true
	} else if !isSupportedOpenAPIVersion(oaVer) {
		return nil, fmt.Errorf("unsupported OpenAPI version %q (supported: 3.0.x, 3.1.x)", oaVer)
	}
	l.raw = doc
	basePath := ""
	if isSwagger2 {
		if bp, ok := doc["basePath"].(string); ok && bp != "" && bp != "/" {
			basePath = bp
		}
	}
	rawPaths, hasPaths := doc["paths"]
	var paths map[string]any
	if hasPaths && rawPaths != nil {
		var ok bool
		paths, ok = rawPaths.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("invalid OpenAPI document: \"paths\" must be an object")
		}
	}
	if paths == nil {
		_, hasWebhooks := doc["webhooks"]
		if !hasWebhooks || strings.HasPrefix(oaVer, "3.0.") || isSwagger2 {
			verLabel := oaVer
			if isSwagger2 {
				verLabel = "Swagger " + swVer
			} else {
				verLabel = "OpenAPI " + oaVer
			}
			fmt.Fprintf(os.Stderr, "warning: %s document has no \"paths\" field; treating as empty spec\n", verLabel)
		}
		return &ir.Contract{Swagger2: isSwagger2}, nil
	}
	var endpoints []ir.Endpoint
	for path, pi := range paths {
		pItem, _ := pi.(map[string]any)
		if pItem == nil {
			continue
		}
		if ref, ok := pItem["$ref"].(string); ok && strings.HasPrefix(ref, "#/") {
			pItem, err = ResolvePathItem(doc, pItem)
			if err != nil {
				return nil, fmt.Errorf("resolve path %q: %w", path, err)
			}
		}
		fullPath := path
		if basePath != "" {
			fullPath = strings.TrimSuffix(basePath, "/") + "/" + strings.TrimPrefix(path, "/")
		}
		pathParams := mergeParams(nil, pItem["parameters"])
		for method, oi := range pItem {
			m := strings.ToUpper(method)
			if !isHTTPMethod(m) {
				continue
			}
			op, _ := oi.(map[string]any)
			if op == nil {
				continue
			}
			ep := ir.Endpoint{
				Method: m,
				Path:   ir.DocumentPath(fullPath),
			}
			if s, ok := op["summary"].(string); ok {
				ep.Summary = s
			}
			params := mergeParams(pathParams, op["parameters"])
			visited := map[string]bool{}
			epParams, swBody, swContentType := l.resolveParameters(params, visited)
			ep.Parameters = epParams
			if rb, ok := op["requestBody"]; ok {
				ep.RequestBody, ep.RequestContentType, ep.RequestBodyRequired = l.resolveRequestBody(rb, copyRefVisited(visited))
			} else if swBody != nil {
				ep.RequestBody = swBody
				ep.RequestContentType = swContentType
			}
			ep.Responses = l.resolveResponses(op["responses"], copyRefVisited(visited))
			endpoints = append(endpoints, ep)
		}
	}
	return &ir.Contract{Endpoints: endpoints, Swagger2: isSwagger2}, nil
}

func isHTTPMethod(m string) bool {
	switch m {
	case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS", "TRACE":
		return true
	}
	return false
}

func mergeParams(a []any, b any) []any {
	out := append([]any{}, a...)
	if x, ok := b.([]any); ok {
		out = append(out, x...)
	}
	return out
}

func (l *Loader) resolveParameters(params []any, visited map[string]bool) ([]ir.Parameter, *ir.Schema, string) {
	byKey := map[string]ir.Parameter{}
	var order []string
	var swaggerBody *ir.Schema
	var formProps map[string]*ir.Schema
	for _, p := range params {
		pm, ok := p.(map[string]any)
		if !ok {
			continue
		}
		pm = l.derefMap(pm, copyRefVisited(visited))
		if pm == nil {
			continue
		}
		name, _ := pm["name"].(string)
		in, _ := pm["in"].(string)
		req, _ := pm["required"].(bool)
		desc, _ := pm["description"].(string)

		// Swagger 2.0 in: body -> RequestBody
		if in == "body" {
			sch := l.schemaFrom(pm["schema"], copyRefVisited(visited))
			if sch != nil {
				sch.Required = req
				if desc != "" && sch.Description == "" {
					sch.Description = desc
				}
				swaggerBody = sch
			}
			continue
		}
		// Swagger 2.0 in: formData -> multipart/form-data RequestBody
		if in == "formData" {
			if formProps == nil {
				formProps = map[string]*ir.Schema{}
			}
			var sch *ir.Schema
			if t, _ := pm["type"].(string); t == "file" {
				sch = &ir.Schema{Type: "string", Format: "binary"}
			} else if pm["schema"] != nil {
				sch = l.schemaFrom(pm["schema"], copyRefVisited(visited))
			} else {
				sch = l.schemaFrom(pm, copyRefVisited(visited))
			}
			if sch == nil {
				sch = &ir.Schema{Type: "string"}
			}
			sch.Required = req
			if desc != "" && sch.Description == "" {
				sch.Description = desc
			}
			formProps[name] = sch
			continue
		}

		param := ir.Parameter{Name: name, In: in, Required: req, Description: desc}
		param.Style, _ = pm["style"].(string)
		key := param.Key()
		if _, exists := byKey[key]; !exists {
			order = append(order, key)
		}
		var sch *ir.Schema
		if pm["schema"] != nil {
			sch = l.schemaFrom(pm["schema"], copyRefVisited(visited))
		} else if pm["type"] != nil {
			// Swagger 2.0 inline parameter type/format/items
			sch = l.schemaFrom(pm, copyRefVisited(visited))
		}
		param.Schema = sch
		byKey[key] = param
	}
	out := make([]ir.Parameter, 0, len(order))
	for _, k := range order {
		out = append(out, byKey[k])
	}
	if swaggerBody != nil {
		return out, swaggerBody, "application/json"
	}
	if len(formProps) > 0 {
		return out, &ir.Schema{Type: "object", Properties: formProps}, "multipart/form-data"
	}
	return out, nil, ""
}

// ResolvePathItem follows document-local references only. Keep the closest
// sibling fields and never modify a component shared by several paths.
func ResolvePathItem(doc, item map[string]any) (map[string]any, error) {
	return (&Loader{raw: doc}).resolveObject(item, map[string]bool{})
}

func (l *Loader) resolveObject(item map[string]any, visited map[string]bool) (map[string]any, error) {
	if _, ok := item["$ref"]; !ok {
		return item, nil
	}
	out := map[string]any{}
	for {
		for key, v := range item {
			if _, exists := out[key]; key != "$ref" && !exists {
				out[key] = v
			}
		}
		raw, exists := item["$ref"]
		if !exists {
			return out, nil
		}
		ref, ok := raw.(string)
		if !ok || !strings.HasPrefix(ref, "#/") {
			return nil, fmt.Errorf("expected a local JSON pointer")
		}
		if visited[ref] {
			return nil, fmt.Errorf("cyclic reference %q", ref)
		}
		visited[ref] = true
		item, _ = l.resolveRefValue(ref).(map[string]any)
		if item == nil {
			return nil, fmt.Errorf("unresolved reference %q", ref)
		}
	}
}

func (l *Loader) derefMap(pm map[string]any, visited map[string]bool) map[string]any {
	item, _ := l.resolveObject(pm, visited)
	return item
}

func (l *Loader) resolveRequestBody(rb any, visited map[string]bool) (*ir.Schema, string, *bool) {
	m, ok := rb.(map[string]any)
	if !ok {
		return nil, "", nil
	}
	m = l.derefMap(m, visited)
	if m == nil {
		return nil, "", nil
	}
	content, _ := m["content"].(map[string]any)
	if content == nil {
		return nil, "", nil
	}
	schema, mt := l.pickMediaSchema(content, visited)
	required, _ := m["required"].(bool)
	return schema, mt, &required
}

func (l *Loader) pickMediaSchema(content map[string]any, visited map[string]bool) (*ir.Schema, string) {
	if s := content["application/json"]; s != nil {
		if sm, ok := s.(map[string]any); ok {
			return l.schemaFrom(sm["schema"], visited), "application/json"
		}
	}
	for _, mt := range sortedMapKeys(content) {
		if strings.Contains(mt, "json") {
			if sm, ok := content[mt].(map[string]any); ok {
				return l.schemaFrom(sm["schema"], visited), mt
			}
		}
	}
	for _, mt := range sortedMapKeys(content) {
		if sm, ok := content[mt].(map[string]any); ok {
			return l.schemaFrom(sm["schema"], visited), mt
		}
	}
	return nil, ""
}

func (l *Loader) pickJSONSchema(content map[string]any, visited map[string]bool) *ir.Schema {
	s, _ := l.pickMediaSchema(content, visited)
	return s
}

func (l *Loader) resolveResponses(responses any, visited map[string]bool) map[string]*ir.Schema {
	rm, ok := responses.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]*ir.Schema{}
	// Preserve redirects on import and re-export. The diff engine still
	// selects only 2xx schemas for success-body comparisons.
	for code, r := range rm {
		if strings.HasPrefix(code, "2") || strings.HasPrefix(code, "3") {
			out[code] = l.responseSchema(r, copyRefVisited(visited))
		}
	}
	return out
}

func (l *Loader) responseSchema(r any, visited map[string]bool) *ir.Schema {
	m, ok := r.(map[string]any)
	if !ok {
		return nil
	}
	m = l.derefMap(m, visited)
	if m == nil {
		return nil
	}
	content, _ := m["content"].(map[string]any)
	if content != nil {
		return l.pickJSONSchema(content, visited)
	}
	// Swagger 2.0 response.schema
	if swSchema, ok := m["schema"]; ok {
		return l.schemaFrom(swSchema, visited)
	}
	return nil
}

func (l *Loader) schemaFrom(v any, visited map[string]bool) *ir.Schema {
	if v == nil {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if ref, ok := m["$ref"].(string); ok {
		if visited[ref] {
			return &ir.Schema{Type: "object"}
		}
		visited[ref] = true
		defer delete(visited, ref)
		resolved := l.resolveRefValue(ref)
		sch := l.schemaFrom(resolved, visited)
		// OpenAPI 3.1 allows sibling description alongside $ref
		if sch != nil {
			if d, ok := m["description"].(string); ok && d != "" && sch.Description == "" {
				cp := *sch
				cp.Description = d
				return &cp
			}
		}
		return sch
	}
	if allOf, ok := m["allOf"].([]any); ok {
		return l.mergeAllOf(m, allOf, visited)
	}
	// Preserve alternatives, including OpenAPI 3.1 nullable unions.
	for _, unionKey := range []string{"anyOf", "oneOf"} {
		if parts, ok := m[unionKey].([]any); ok && len(parts) > 0 {
			if sch := l.unwrapNullableUnion(m, parts, visited); sch != nil {
				return sch
			}
		}
	}
	s := &ir.Schema{Properties: map[string]*ir.Schema{}, Default: m["default"]}
	switch t := m["type"].(type) {
	case string:
		if t == "file" {
			s.Type = "string"
			s.Format = "binary"
		} else {
			s.Type = t
		}
	case []any:
		// OpenAPI 3.1 JSON Schema type array, e.g. ["string", "null"]
		for _, elem := range t {
			ts, ok := elem.(string)
			if !ok {
				continue
			}
			if ts == "null" {
				s.Nullable = true
			} else if s.Type == "" {
				s.Type = ts
			}
		}
	default:
		if m["properties"] != nil {
			s.Type = "object"
		}
	}
	if f, ok := m["format"].(string); ok {
		s.Format = f
	}
	if d, ok := m["description"].(string); ok {
		s.Description = d
	}
	if n, ok := m["nullable"].(bool); ok {
		s.Nullable = n
	}
	if values, ok := m["enum"].([]any); ok {
		for _, value := range values {
			if text, ok := value.(string); ok && s.Type == "string" {
				s.Enum = append(s.Enum, text)
			} else if n, ok := schemaInteger(value); ok && s.Type == "integer" {
				s.IntegerEnum = append(s.IntegerEnum, n)
			}
		}
	}
	if values, ok := m["additionalProperties"].(map[string]any); ok {
		s.AdditionalProperties = l.schemaFrom(values, copyRefVisited(visited))
		if s.Type == "" {
			s.Type = "object"
		}
	}
	if items, ok := m["items"]; ok {
		s.Type = "array"
		s.Items = l.schemaFrom(items, copyRefVisited(visited))
	}
	if s.Type == "array" {
		s.MinItems = arrayBound(m["minItems"])
		s.MaxItems = arrayBound(m["maxItems"])
	}
	if props, ok := m["properties"].(map[string]any); ok {
		s.Type = "object"
		for name, pv := range props {
			s.Properties[name] = l.propertySchema(pv, visited)
		}
	}
	// A dictionary can require named keys even without a properties block.
	// Never mark all values required when only a single key is constrained.
	if req, ok := m["required"].([]any); ok {
		for _, raw := range req {
			name, ok := raw.(string)
			if !ok {
				continue
			}
			if p, ok := s.Properties[name]; ok {
				p.Required = true
			} else if s.AdditionalProperties != nil {
				field := *s.AdditionalProperties
				field.Required = true
				s.Properties[name] = &field
			}
		}
	}
	if s.Type == "" {
		if s.Items != nil {
			s.Type = "array"
		} else if len(s.Properties) > 0 {
			s.Type = "object"
		} else {
			s.Type = "any"
		}
	}
	return s
}

func schemaInteger(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(n), float64(int64(n)) == n
	}
	return 0, false
}

func arrayBound(v any) *int {
	if n, ok := schemaInteger(v); ok && n >= 0 && int64(int(n)) == n {
		bound := int(n)
		return &bound
	}
	return nil
}

func (l *Loader) unwrapNullableUnion(parent map[string]any, parts []any, visited map[string]bool) *ir.Schema {
	var nonNull []any
	hasNull := false
	for _, p := range parts {
		if pm, ok := p.(map[string]any); ok {
			if t, _ := pm["type"].(string); t == "null" {
				hasNull = true
				continue
			}
		}
		nonNull = append(nonNull, p)
	}
	if len(nonNull) == 0 || parent["properties"] != nil {
		return nil
	}
	var alternatives []*ir.Schema
	for _, part := range nonNull {
		if sch := l.schemaFrom(part, copyRefVisited(visited)); sch != nil {
			alternatives = append(alternatives, sch)
		}
	}
	s := ir.Union(alternatives)
	if v, ok := parent["default"]; ok {
		s.Default = v
	}
	s.Nullable = s.Nullable || hasNull || parent["nullable"] == true
	if d, ok := parent["description"].(string); ok && s.Description == "" {
		s.Description = d
	}
	return s
}

func (l *Loader) propertySchema(raw any, visited map[string]bool) *ir.Schema {
	child := l.schemaFrom(raw, copyRefVisited(visited))
	if child == nil {
		child = &ir.Schema{Type: "any"}
	}
	if field, ok := raw.(map[string]any); ok && field["readOnly"] == true {
		child.ReadOnly = true
	}
	return child
}

func (l *Loader) mergeAllOf(parent map[string]any, parts []any, visited map[string]bool) *ir.Schema {
	merged := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
	requiredSet := map[string]bool{}
	var scalar *ir.Schema
	for _, p := range parts {
		l.collectRequiredFromPart(p, requiredSet)
		sch := l.schemaFrom(p, copyRefVisited(visited))
		if sch == nil {
			continue
		}
		if sch.Type != "object" || len(sch.Properties) == 0 {
			scalar = sch
			continue
		}
		for k, v := range sch.Properties {
			merged.Properties[k] = v
			if v.Required {
				requiredSet[k] = true
			}
		}
	}
	if props, ok := parent["properties"].(map[string]any); ok {
		if req, ok := parent["required"].([]any); ok {
			for _, r := range req {
				if name, ok := r.(string); ok {
					requiredSet[name] = true
				}
			}
		}
		for name, pv := range props {
			merged.Properties[name] = l.propertySchema(pv, visited)
		}
	}
	if len(merged.Properties) == 0 && scalar != nil {
		return scalar
	}
	for name := range requiredSet {
		if p, ok := merged.Properties[name]; ok {
			p.Required = true
		}
	}
	return merged
}

func (l *Loader) collectRequiredFromPart(p any, requiredSet map[string]bool) {
	partMap, ok := p.(map[string]any)
	if !ok {
		return
	}
	if ref, ok := partMap["$ref"].(string); ok {
		resolved := l.resolveRefValue(ref)
		partMap, _ = resolved.(map[string]any)
		if partMap == nil {
			return
		}
	}
	if req, ok := partMap["required"].([]any); ok {
		for _, r := range req {
			if name, ok := r.(string); ok {
				requiredSet[name] = true
			}
		}
	}
}

func (l *Loader) resolveRefValue(ref string) any {
	if !strings.HasPrefix(ref, "#/") {
		return nil
	}
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	var cur any = l.raw
	for _, seg := range parts {
		seg = unescapeRefSegment(seg)
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[seg]
	}
	return cur
}

func unescapeRefSegment(seg string) string {
	if u, err := url.PathUnescape(seg); err == nil {
		seg = u
	}
	seg = strings.ReplaceAll(seg, "~1", "/")
	seg = strings.ReplaceAll(seg, "~0", "~")
	return seg
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func copyRefVisited(v map[string]bool) map[string]bool {
	out := make(map[string]bool, len(v))
	for k, val := range v {
		out[k] = val
	}
	return out
}

func yamlScalarVersion(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case int:
		return fmt.Sprintf("%d", x)
	case int64:
		return fmt.Sprintf("%d", x)
	case float64:
		return strings.TrimSpace(fmt.Sprintf("%g", x))
	default:
		return ""
	}
}

func isSupportedOpenAPIVersion(v string) bool {
	parts := strings.Split(strings.TrimSpace(v), ".")
	if len(parts) != 3 {
		return false
	}
	if parts[0] != "3" || (parts[1] != "0" && parts[1] != "1") {
		return false
	}
	patch := parts[2]
	if idx := strings.IndexByte(patch, '-'); idx >= 0 {
		patch = patch[:idx]
	}
	if patch == "" {
		return false
	}
	for i := 0; i < len(patch); i++ {
		if patch[i] < '0' || patch[i] > '9' {
			return false
		}
	}
	return true
}
