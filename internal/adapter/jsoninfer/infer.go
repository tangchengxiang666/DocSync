package jsoninfer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

var (
	reBarePostmanVar = regexp.MustCompile(`:\s*\{\{[^}]+\}\}`)
	reQuotedPostman  = regexp.MustCompile(`"\{\{[^}]+\}\}"`)
)

// PreprocessPostmanJSON makes Postman {{var}} placeholders JSON-parseable.
func PreprocessPostmanJSON(raw []byte) []byte {
	s := string(raw)
	s = reBarePostmanVar.ReplaceAllString(s, `: "__pm_var__"`)
	s = reQuotedPostman.ReplaceAllString(s, `"__pm_var__"`)
	return []byte(s)
}

// FromJSONExample infers a schema from a JSON example document.
func FromJSONExample(raw []byte) (*ir.Schema, error) {
	raw = PreprocessPostmanJSON(bytes.TrimSpace(raw))
	if len(raw) == 0 {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return fromValue(v), nil
}

// FromJSONSchemaDraft parses JSON Schema draft-04 style maps into ir.Schema.
func FromJSONSchemaDraft(raw []byte) (*ir.Schema, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	wrapped := []byte(`{"openapi":"3.0.3","info":{"title":"x","version":"1"},"components":{"schemas":{"S":` + string(raw) + `}},"paths":{"/x":{"get":{"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/S"}}}}}}}}}`)
	c2, err := openapi.LoadBytes(wrapped, true)
	if err != nil {
		return fromValueMap(raw)
	}
	if len(c2.Endpoints) > 0 && c2.Endpoints[0].Responses != nil && c2.Endpoints[0].Responses["200"] != nil {
		return c2.Endpoints[0].Responses["200"], nil
	}
	return fromValueMap(raw)
}

func fromValueMap(raw []byte) (*ir.Schema, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return schemaFromMap(m), nil
}

func schemaFromMap(m map[string]any) *ir.Schema {
	if t, ok := m["type"].(string); ok && t == "object" {
		s := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
		if props, ok := m["properties"].(map[string]any); ok {
			for name, pv := range props {
				if pm, ok := pv.(map[string]any); ok {
					s.Properties[name] = schemaFromMap(pm)
				}
			}
		}
		if req, ok := m["required"].([]any); ok {
			for _, r := range req {
				if rn, ok := r.(string); ok {
					if p := s.Properties[rn]; p != nil {
						p.Required = true
					}
				}
			}
		}
		return s
	}
	if t, ok := m["type"].(string); ok {
		s := &ir.Schema{Type: t}
		if f, ok := m["format"].(string); ok {
			s.Format = f
		}
		if items, ok := m["items"].(map[string]any); ok {
			s.Items = schemaFromMap(items)
		}
		return s
	}
	return &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
}

func fromValue(v any) *ir.Schema {
	switch x := v.(type) {
	case nil:
		return &ir.Schema{Type: "any", Nullable: true}
	case bool:
		return &ir.Schema{Type: "boolean"}
	case float64:
		if x == float64(int64(x)) {
			return &ir.Schema{Type: "integer"}
		}
		return &ir.Schema{Type: "number"}
	case string:
		if x == "__pm_var__" {
			return &ir.Schema{Type: "string"}
		}
		return &ir.Schema{Type: "string", Example: x}
	case []any:
		s := &ir.Schema{Type: "array"}
		if len(x) > 0 {
			s.Items = fromValue(x[0])
		} else {
			s.Items = &ir.Schema{Type: "any"}
		}
		return s
	case map[string]any:
		s := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}, RequiredFieldsUnknown: true}
		for k, val := range x {
			s.Properties[k] = fromValue(val)
		}
		return s
	default:
		return &ir.Schema{Type: "any"}
	}
}

// MergeSchemas merges multiple inferred schemas (union properties, widen types).
func MergeSchemas(schemas ...*ir.Schema) *ir.Schema {
	var nonNil []*ir.Schema
	for _, s := range schemas {
		if s != nil {
			nonNil = append(nonNil, s)
		}
	}
	if len(nonNil) == 0 {
		return nil
	}
	if len(nonNil) == 1 {
		return nonNil[0]
	}
	out := cloneSchema(nonNil[0])
	for _, s := range nonNil[1:] {
		out = mergeTwo(out, s)
	}
	return out
}

func mergeTwo(a, b *ir.Schema) *ir.Schema {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.Type != b.Type {
		if a.Type == "" {
			return b
		}
		if b.Type == "" {
			return a
		}
		if a.Type == "any" || b.Type == "any" {
			cp := *a
			cp.Type = "any"
			return &cp
		}
	}
	if a.Type == "object" {
		if a.Properties == nil {
			a.Properties = map[string]*ir.Schema{}
		}
		for k, bv := range b.Properties {
			if av, ok := a.Properties[k]; ok {
				a.Properties[k] = mergeTwo(av, bv)
			} else {
				a.Properties[k] = bv
			}
		}
		return a
	}
	if a.Type == "array" {
		a.Items = mergeTwo(a.Items, b.Items)
	}
	return a
}

func cloneSchema(s *ir.Schema) *ir.Schema {
	if s == nil {
		return nil
	}
	cp := *s
	if len(s.Properties) > 0 {
		cp.Properties = make(map[string]*ir.Schema, len(s.Properties))
		for k, v := range s.Properties {
			cp.Properties[k] = cloneSchema(v)
		}
	}
	if s.Items != nil {
		cp.Items = cloneSchema(s.Items)
	}
	return &cp
}

// ToJSONExample generates a minimal JSON example from a schema.
func ToJSONExample(s *ir.Schema) ([]byte, error) {
	return json.MarshalIndent(toExampleValue(s, make(map[*ir.Schema]bool), false), "", "  ")
}

// ExampleValue returns a JSON-compatible sample, preferring source examples
// and enums. Postman serialization above retains its minimal example policy.
func ExampleValue(s *ir.Schema) any {
	return toExampleValue(s, make(map[*ir.Schema]bool), true)
}

// Preserve numeric and boolean types when examples come from string annotations.
func annotatedExample(s *ir.Schema) (any, bool) {
	hint := s.Example
	if hint == "" && len(s.Enum) > 0 {
		hint = s.Enum[0]
	}
	if hint == "" {
		return nil, false
	}
	if s.Type == "string" || s.Type == "any" {
		return hint, true
	}
	var v any
	dec := json.NewDecoder(strings.NewReader(hint))
	dec.UseNumber()
	if !json.Valid([]byte(hint)) || dec.Decode(&v) != nil {
		return nil, false
	}
	switch x := v.(type) {
	case json.Number:
		_, err := x.Int64()
		return x, s.Type == "number" || (s.Type == "integer" && err == nil)
	case bool:
		return x, s.Type == "boolean"
	case []any:
		return x, s.Type == "array"
	case map[string]any:
		return x, s.Type == "object"
	default:
		return nil, false
	}
}

func toExampleValue(s *ir.Schema, active map[*ir.Schema]bool, useHints bool) any {
	if s == nil {
		return map[string]any{}
	}
	if active[s] {
		return nil
	}
	active[s] = true
	defer delete(active, s)
	if useHints {
		if v, ok := annotatedExample(s); ok {
			return v
		}
	}
	switch s.Type {
	case "boolean":
		return false
	case "integer", "number":
		value := 0.0
		if s.Type == "number" {
			// A whole value would round-trip through JSON as an integer.
			value = 0.5
		}
		if useHints && s.Minimum != nil {
			value = max(value, *s.Minimum)
		}
		if useHints && s.Maximum != nil {
			value = min(value, *s.Maximum)
		}
		return value
	case "array":
		if s.Items != nil {
			return []any{toExampleValue(s.Items, active, useHints)}
		}
		return []any{}
	case "object", "":
		m := map[string]any{}
		for k, p := range s.Properties {
			m[k] = toExampleValue(p, active, useHints)
		}
		return m
	default:
		if !useHints || s.Example != "" {
			return s.Example
		}
		if s.Type == "any" {
			return nil
		}
		switch s.Format {
		case "date":
			return "2026-01-01"
		case "date-time":
			return "2026-01-01T00:00:00Z"
		case "uuid":
			return "00000000-0000-4000-8000-000000000001"
		case "binary":
			return "<file>"
		}
		return "string"
	}
}

// TryInfer tries JSON example first, then JSON Schema draft body.
func TryInfer(raw []byte, isJSONSchema bool) (*ir.Schema, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil
	}
	if isJSONSchema {
		if sch, err := FromJSONSchemaDraft(raw); err == nil && sch != nil {
			return sch, nil
		}
		return FromJSONExample(raw)
	}
	if looksLikeJSONSchemaObject(raw) {
		if sch, err := FromJSONSchemaDraft(raw); err == nil && sch != nil {
			return sch, nil
		}
	}
	return FromJSONExample(raw)
}

func looksLikeJSONSchemaObject(raw []byte) bool {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return false
	}
	if sch, ok := m["$schema"].(string); ok && strings.TrimSpace(sch) != "" {
		return true
	}
	t, _ := m["type"].(string)
	switch t {
	case "object":
		if props, ok := m["properties"].(map[string]any); ok && len(props) > 0 {
			return true
		}
	case "array":
		if items, ok := m["items"].(map[string]any); ok && len(items) > 0 {
			return true
		}
	}
	return false
}

// FormatInferError wraps inference failures.
func FormatInferError(context string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", context, err)
}
