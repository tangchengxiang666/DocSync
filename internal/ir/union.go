package ir

// Union retains alternatives for export. Consumers that only understand
// object fields (query expansion and drift checks) get a conservative view:
// a field is required only when every alternative requires it.
func Union(parts []*Schema) *Schema {
	if len(parts) == 0 {
		return &Schema{Type: "any"}
	}
	if len(parts) == 1 {
		cp := *parts[0]
		return &cp
	}
	s := &Schema{Type: parts[0].Type, AnyOf: parts}
	for _, p := range parts {
		if p.Type != s.Type {
			s.Type = "any"
			return s
		}
	}
	if s.Type != "object" {
		return s
	}
	s.Properties = map[string]*Schema{}
	required := map[string]int{}
	for _, p := range parts {
		for key, field := range p.Properties {
			if field == nil {
				continue
			}
			if field.Required {
				required[key]++
			}
			if old := s.Properties[key]; old == nil {
				cp := *field
				s.Properties[key] = &cp
			} else if old.Type != field.Type {
				s.Properties[key] = &Schema{Type: "any"}
			}
		}
	}
	for key, field := range s.Properties {
		field.Required = required[key] == len(parts)
	}
	return s
}
