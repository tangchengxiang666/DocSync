package nestjs

import (
	"maps"
	"slices"
	"strconv"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Index signatures describe dictionaries. Mapped types instead bind a local
// type variable to each known key, optionally overriding its required flag.
func (p *reader) indexField(depth int) tsField {
	key := p.group()
	f := tsField{name: key.next()}
	switch {
	case key.take(":"):
		f.index = true
	case key.take("in"):
		f.keys = key.readType(depth + 1)
		if f.keys == nil || key.peek() != "" {
			return tsField{}
		}
		remove := p.take("-")
		if !remove {
			p.take("+")
		}
		if p.take("?") {
			f.optionalModifier = "?"
			if remove {
				f.optionalModifier = "-?"
			}
		}
	default:
		return tsField{}
	}
	if p.take(":") {
		f.typ = p.readType(depth)
	}
	return f
}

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
			if s := resolve(a); s != nil && len(s.Enum)+len(s.IntegerEnum) > 0 {
				keys = append(keys, s.Enum...)
				for _, n := range s.IntegerEnum {
					keys = append(keys, strconv.FormatInt(n, 10))
				}
				continue
			}
			return nil
		}
		keys = append(keys, unquote(a.name))
	}
	return keys
}

func propertyNames(s *ir.Schema) []string {
	if s == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(s.Properties))
}

func indexedSchema(t *typeExpr, resolve func(*typeExpr) *ir.Schema) *ir.Schema {
	src := resolve(t.args[0])
	if src == nil {
		return nil
	}
	var choices []*ir.Schema
	for _, key := range literalKeys(t.args[1], resolve) {
		field := src.Properties[key]
		if field == nil {
			field = src.AdditionalProperties
		}
		if field != nil {
			choices = append(choices, field)
		}
	}
	return ir.Union(choices)
}

func (res *resolver) expandMapped(dst *ir.Schema, f tsField, file string, env scope, depth int) {
	resolve := func(arg *typeExpr) *ir.Schema { return res.schema(file, arg, env, depth+1) }
	var src *ir.Schema
	var keys []string
	copySource := false
	if f.keys.name == "keyof" {
		src = resolve(f.keys.args[0])
		keys = propertyNames(src)
		if f.typ.name == "[K]" && f.typ.args[1].name == f.name {
			from, to := f.keys.args[0], f.typ.args[0]
			copySource = identifier(from.name) && from.name == to.name && len(from.args) == 0 && len(to.args) == 0
		}
	} else {
		keys = literalKeys(f.keys, resolve)
	}
	if len(keys) == 0 {
		if f.keys.name == "string" || f.keys.name == "number" || (src != nil && src.AdditionalProperties != nil) {
			dst.AdditionalProperties = resolve(f.typ)
		}
		return
	}
	local := maps.Clone(env)
	if local == nil {
		local = scope{}
	}
	for _, key := range keys {
		if res.nodes >= maxSchemaNodes {
			break
		}
		var original, field *ir.Schema
		if src != nil {
			original = src.Properties[key]
		}
		// Reuse T[K] from the same source rather than expanding all of T
		// for each property. Copy before changing the required flag.
		if original != nil && copySource {
			cp := *original
			field = &cp
			res.nodes++
		} else {
			local[f.name] = boundType{file, expr(strconv.Quote(key)), env}
			field = res.schema(file, f.typ, local, depth+1)
		}
		if field == nil {
			continue
		}
		field.Required = (original == nil || original.Required) && !res.optional[field]
		if f.optionalModifier != "" {
			field.Required = f.optionalModifier == "-?"
		}
		dst.Properties[key] = field
	}
}
