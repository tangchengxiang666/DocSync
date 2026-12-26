package nestjs

import "github.com/tangchengxiang666/DocSync/internal/ir"

// Type arguments belong to the caller's scope, not to the generic declaration.
type scope map[string]boundType
type boundType struct {
	file string
	t    *typeExpr
	env  scope
}

type resolver struct {
	index    *typeIndex
	visiting map[*typeExpr]bool
	optional map[*ir.Schema]bool // undefined affects the binding, not the JSON value
	changed  bool
	nodes    int
}

// In addition to cycles and deep chains, bound the expansion of wide alias
// graphs (e.g. each level contains two references to the previous level).
const maxSchemaNodes = 8192

func (res *resolver) schema(file string, t *typeExpr, env scope, depth int) *ir.Schema {
	if t == nil {
		return &ir.Schema{Type: "string"}
	}
	if depth > maxDepth || res.nodes >= maxSchemaNodes {
		return &ir.Schema{Type: "object"}
	}
	res.nodes++
	resolve := func(arg *typeExpr) *ir.Schema { return res.schema(file, arg, env, depth+1) }
	if arg, ok := env[t.name]; ok {
		return res.schema(arg.file, arg.t, arg.env, depth+1)
	}
	switch t.name {
	case "void", "never", "undefined":
		return nil
	case "any", "unknown":
		return &ir.Schema{Type: "any"}
	case "string", "String":
		return &ir.Schema{Type: "string"}
	case "number", "Number":
		return &ir.Schema{Type: "number"}
	case "boolean", "Boolean", "true", "false":
		return &ir.Schema{Type: "boolean"}
	case "bigint":
		return &ir.Schema{Type: "integer"}
	case "Date":
		return &ir.Schema{Type: "string", Format: "date-time"}
	case "enum":
		return enumSchema(t)
	case "[]":
		return tupleSchema(t, resolve)
	case "keyof":
		return &ir.Schema{Type: "string", Enum: propertyNames(resolve(t.args[0]))}
	case "[K]":
		return indexedSchema(t, resolve)
	case "{}":
		s := object()
		for _, f := range t.fields {
			if f.keys != nil {
				res.expandMapped(s, f, file, env, depth)
				continue
			}
			child := resolve(f.typ)
			if child == nil {
				continue
			}
			if f.index {
				s.AdditionalProperties = child
				continue
			}
			child.Required = f.required && !res.optional[child]
			s.Properties[f.name] = child
		}
		return s
	case "&":
		s := object()
		for _, a := range t.args {
			parent := resolve(a)
			if parent == nil {
				continue
			}
			for name, prop := range parent.Properties {
				s.Properties[name] = prop
			}
			if parent.AdditionalProperties != nil {
				s.AdditionalProperties = parent.AdditionalProperties
			}
		}
		return s
	case "|":
		var parts []*ir.Schema
		nullable, optional := false, false
		var literals []string
		for _, a := range t.args {
			if a.name == "undefined" {
				optional = true
				continue
			}
			if a.name == "null" {
				nullable = true
				continue
			}
			if quoted(a.name) {
				literals = append(literals, unquote(a.name))
				continue
			}
			if part := resolve(a); part != nil {
				optional = optional || res.optional[part]
				parts = append(parts, part)
			}
		}
		if len(literals) > 0 {
			parts = append(parts, &ir.Schema{Type: "string", Enum: literals})
		}
		s := ir.Union(parts)
		if optional {
			if res.optional == nil {
				res.optional = map[*ir.Schema]bool{}
			}
			res.optional[s] = true
		}
		s.Nullable = s.Nullable || nullable
		if nullable {
			s.Name = ""
		}
		return s
	case "Promise", "Readonly", "Observable":
		if len(t.args) > 0 {
			return resolve(t.args[0])
		}
	case "Array", "ReadonlyArray":
		s := &ir.Schema{Type: "array"}
		if len(t.args) > 0 {
			s.Items = resolve(t.args[0])
		}
		return s
	case "Record", "Partial", "Required", "Pick", "Omit":
		if len(t.args) > 0 {
			return mappedSchema(t, resolve)
		}
	}
	if quoted(t.name) {
		return &ir.Schema{Type: "string", Enum: []string{unquote(t.name)}}
	}
	if numericDefault.MatchString(t.name) {
		return &ir.Schema{Type: "number"}
	}
	def := res.lookup(file, t.name)
	if t.name == "Result" && len(t.args) > 0 && (def == nil || def.body.name == "{}" && len(def.body.fields) == 0) {
		return resolve(t.args[0])
	}
	if def == nil {
		return &ir.Schema{Type: "object"}
	}
	res.changed = res.changed || res.index.dirty[def.file]
	// Box<Box<string>> has two distinct call sites. Only revisiting the
	// same reference on the active path is recursion for a generic.
	key := def.body
	if len(def.params) > 0 {
		key = t
	}
	if res.visiting[key] {
		return &ir.Schema{Type: "object"}
	}
	res.visiting[key] = true
	defer delete(res.visiting, key)
	var local scope
	if len(def.params) > 0 {
		local = scope{}
		for i, name := range def.params {
			if i < len(t.args) {
				local[name] = boundType{file, t.args[i], env}
			}
		}
	}
	s := res.schema(def.file, def.body, local, depth+1)
	// Only concrete unambiguous declarations may share a component name.
	if s != nil && s.Type == "object" && !def.alias && len(def.params) == 0 && res.index.unique[def.name] == def {
		s.Name = def.name
	}
	return s
}

func object() *ir.Schema { return &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}} }
