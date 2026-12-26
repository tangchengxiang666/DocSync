package nestjs

import "strings"

// Types are parsed once, then resolved in the declaring file's scope. A
// reference is deliberately not expanded here: aliases can be recursive.
type typeExpr struct {
	name   string
	args   []*typeExpr
	fields []tsField
}

type tsField struct {
	name             string
	typ              *typeExpr
	required         bool
	index            bool
	rest             bool
	keys             *typeExpr
	optionalModifier string
}

type tsType struct {
	name, file string
	alias      bool
	params     []string
	body       *typeExpr
}

func expr(name string, args ...*typeExpr) *typeExpr { return &typeExpr{name: name, args: args} }

func (p *reader) readType(depth int) *typeExpr {
	if depth > maxDepth {
		return nil
	}
	p.take("|")
	var choices []*typeExpr
	for {
		var terms []*typeExpr
		p.take("&")
		for {
			t := p.atom(depth)
			if t == nil {
				break
			}
			for p.peek() == "[" && p.tokens[p.i].close > p.i {
				save := p.i
				key := p.group()
				if key.peek() == "" {
					t = expr("Array", t)
					continue
				}
				arg := key.readType(depth + 1)
				if arg == nil || key.peek() != "" {
					// A following index signature belongs to the next member.
					p.i = save
					break
				}
				t = expr("[K]", t, arg)
			}
			terms = append(terms, t)
			if !p.take("&") {
				break
			}
		}
		if len(terms) == 0 {
			break
		}
		t := terms[0]
		if len(terms) > 1 {
			t = expr("&", terms...)
		}
		choices = append(choices, t)
		if !p.take("|") {
			break
		}
	}
	switch len(choices) {
	case 0:
		return nil
	case 1:
		return choices[0]
	default:
		return expr("|", choices...)
	}
}

func (p *reader) atom(depth int) *typeExpr {
	if depth > maxDepth {
		return nil
	}
	p.take("readonly")
	switch p.peek() {
	case "keyof":
		p.next()
		if base := p.atom(depth + 1); base != nil {
			return expr("keyof", base)
		}
		return nil
	case "[":
		inner := p.group()
		return inner.tuple(depth + 1)
	case "{":
		inner := p.group()
		return inner.members(depth+1, nil)
	case "(":
		inner := p.group()
		if p.take("=>") {
			p.readType(depth + 1)
			return expr("function")
		}
		return inner.readType(depth + 1)
	}
	name := p.peek()
	if !identifier(name) && !quoted(name) && !numericDefault.MatchString(name) {
		return nil
	}
	p.next()
	for p.take(".") {
		name += "." + p.next()
	}
	t := expr(name)
	if p.take("<") {
		for p.peek() != "" && p.peek() != ">" {
			arg := p.readType(depth + 1)
			if arg == nil {
				break
			}
			t.args = append(t.args, arg)
			if !p.take(",") {
				break
			}
		}
		p.take(">")
	}
	return t
}

func (p *reader) typeParams(depth int) []string {
	if !p.take("<") {
		return nil
	}
	var names []string
	for identifier(p.peek()) {
		names = append(names, p.next())
		if p.take("extends") {
			p.readType(depth + 1)
		}
		if p.take("=") {
			p.readType(depth + 1)
		}
		if !p.take(",") {
			break
		}
	}
	p.take(">")
	return names
}

func (p *reader) modifiers() (static bool) {
	for {
		switch p.peek() {
		case "public", "private", "protected", "readonly", "declare", "static", "abstract", "override", "async", "get", "set":
			save := p.i
			p.next()
			if identifier(p.peek()) || quoted(p.peek()) || p.peek() == "[" {
				static = static || p.tokens[save].text == "static"
				continue
			}
			p.i = save
		}
		return
	}
}

// The same member grammar handles inline types, classes and interfaces.
// Only class methods with HTTP decorators are considered route handlers.
func (p *reader) members(depth int, method func(string, decorators, reader, *typeExpr)) *typeExpr {
	obj := expr("{}")
	if depth > maxDepth {
		return obj
	}
	for p.peek() != "" {
		ds := p.decorators()
		static := p.modifiers()
		if p.peek() == "[" {
			if f := p.indexField(depth); f.typ != nil {
				obj.fields = append(obj.fields, f)
			}
			continue
		}
		if !identifier(p.peek()) && !quoted(p.peek()) && !numericDefault.MatchString(p.peek()) {
			p.group()
			continue
		}
		name := unquote(p.next())
		optional := p.take("?")
		p.take("!")
		p.typeParams(depth)
		if p.peek() == "(" {
			params := p.group()
			var result *typeExpr
			if p.take(":") {
				result = p.readType(depth)
			}
			if method != nil {
				method(name, ds, params, result)
			}
			if p.peek() == "{" {
				p.group()
			}
			continue
		}
		if p.take(":") {
			t := p.readType(depth)
			if t != nil && t.name != "function" && !static {
				f := tsField{name: name, required: !optional, typ: t}
				for _, d := range ds {
					switch d.name {
					case "IsOptional", "ApiPropertyOptional":
						f.required = false
					case "ApiProperty":
						if required := d.args.option("required").peek(); required == "true" || required == "false" {
							f.required = required == "true"
						}
					case "IsNotEmpty":
						f.required = true
					}
					if d.name == "ApiProperty" || d.name == "ApiPropertyOptional" {
						if key := d.args.option("name").peek(); quoted(key) {
							f.name = unquote(key)
						}
					}
				}
				obj.fields = append(obj.fields, f)
			}
		}
		if p.take("=") {
			p.skipValue()
		}
	}
	return obj
}

// Nest's mapped-type constructors and TypeScript utility types share the
// same projection rules. Literal key lists become a union of property names.
func (p *reader) baseType(depth int) *typeExpr {
	if depth > maxDepth {
		return nil
	}
	t := p.readType(depth)
	if t == nil || p.peek() != "(" {
		return t
	}
	call := p.group()
	switch t.name {
	case "PartialType", "OmitType", "PickType", "IntersectionType":
	default:
		return t
	}
	t.name = strings.TrimSuffix(t.name, "Type")
	if t.name == "Intersection" {
		t.name = "&"
	}
	for call.peek() != "" {
		if call.peek() == "[" {
			keys := call.group()
			list := expr("|")
			for quoted(keys.peek()) {
				list.args = append(list.args, expr(keys.next()))
				if !keys.take(",") {
					break
				}
			}
			t.args = append(t.args, list)
			break
		}
		next := call.baseType(depth + 1)
		if next == nil {
			break
		}
		t.args = append(t.args, next)
		if !call.take(",") {
			break
		}
	}
	return t
}
