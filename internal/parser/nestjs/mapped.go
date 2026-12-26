package nestjs

import "github.com/tangchengxiang666/DocSync/internal/ir"

// Projection results are anonymous: reusing the base's component name would
// also change the schema of endpoints using the unmodified DTO.
func mappedSchema(t *typeExpr, resolve func(*typeExpr) *ir.Schema) *ir.Schema {
	if t.name == "Record" {
		s := object()
		if len(t.args) < 2 {
			return s
		}
		keys := literalKeys(t.args[0], resolve)
		if len(keys) == 0 {
			s.AdditionalProperties = resolve(t.args[1])
		}
		for _, key := range keys {
			// Charge each expansion against the resolver's node budget.
			if field := resolve(t.args[1]); field != nil {
				field.Required = true
				s.Properties[key] = field
			}
		}
		return s
	}
	s := resolve(t.args[0])
	if s == nil {
		return nil
	}
	s.Name = ""
	keys := map[string]bool{}
	if len(t.args) > 1 {
		for _, name := range literalKeys(t.args[1], resolve) {
			keys[name] = true
		}
	}
	for name, field := range s.Properties {
		switch t.name {
		case "Partial", "Required":
			field.Required = t.name == "Required"
		case "Pick", "Omit":
			if (t.name == "Pick") != keys[name] {
				delete(s.Properties, name)
			}
		}
	}
	return s
}

func literalKeys(t *typeExpr, resolve func(*typeExpr) *ir.Schema) []string {
	parts := t.args
	if t.name != "|" {
		parts = []*typeExpr{t}
	}
	var keys []string
	for _, a := range parts {
		if !quoted(a.name) && !numericDefault.MatchString(a.name) {
			// Keys can themselves be type aliases (for example 'a' | 'b').
			if s := resolve(a); s != nil && len(s.Enum) > 0 {
				keys = append(keys, s.Enum...)
				continue
			}
			return nil
		}
		keys = append(keys, unquote(a.name))
	}
	return keys
}
