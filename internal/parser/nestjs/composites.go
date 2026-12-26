package nestjs

import (
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Accept literals and references to earlier members without executing code.
// Unknown initializers must not turn into a partial, overly restrictive enum.
func (p *reader) enumMembers(enumName string) *typeExpr {
	t := expr("enum")
	members := map[string]string{}
	seen := map[string]bool{}
	var next int64
	valid := true
	for p.peek() != "" {
		name := unquote(p.next())
		value := ""
		if p.take("=") {
			sign := ""
			if p.take("-") {
				sign = "-"
			} else {
				p.take("+")
			}
			raw := p.next()
			switch {
			case quoted(raw) && !strings.Contains(raw, "${"):
				value = strconv.Quote(unquote(raw))
			case identifier(raw):
				if raw == enumName && p.take(".") {
					raw = p.next()
				}
				value = members[raw]
			default:
				if n, err := strconv.ParseInt(sign+raw, 0, 64); err == nil {
					value = strconv.FormatInt(n, 10)
				}
			}
		} else if valid {
			value = strconv.FormatInt(next, 10)
		}
		if value == "" || (p.peek() != "" && p.peek() != ",") {
			return expr("unknown")
		}
		members[name] = value
		if !seen[value] {
			t.args = append(t.args, expr(value))
			seen[value] = true
		}
		n, err := strconv.ParseInt(value, 10, 64)
		valid = err == nil && n < math.MaxInt64
		next = n + 1
		p.take(",")
	}
	return t
}

func enumSchema(t *typeExpr) *ir.Schema {
	text := &ir.Schema{Type: "string"}
	number := &ir.Schema{Type: "integer"}
	for _, a := range t.args {
		if quoted(a.name) {
			v, _ := strconv.Unquote(a.name)
			text.Enum = append(text.Enum, v)
		} else if n, err := strconv.ParseInt(a.name, 10, 64); err == nil {
			number.IntegerEnum = append(number.IntegerEnum, n)
		}
	}
	var choices []*ir.Schema
	if len(text.Enum) > 0 {
		choices = append(choices, text)
	}
	if len(number.IntegerEnum) > 0 {
		choices = append(choices, number)
	}
	return ir.Union(choices)
}

func (p *reader) tuple(depth int) *typeExpr {
	t := expr("[]")
	for p.peek() != "" {
		rest := p.take("...")
		optional := false
		if identifier(p.peek()) {
			save := p.i
			p.next()
			optional = p.take("?")
			if !p.take(":") {
				optional, p.i = false, save
			}
		}
		typ := p.readType(depth)
		if typ == nil {
			return expr("Array")
		}
		optional = p.take("?") || optional
		t.fields = append(t.fields, tsField{typ: typ, rest: rest, required: !optional && !rest})
		if !p.take(",") {
			break
		}
	}
	return t
}

// OpenAPI 3.0 accepts one items schema for the whole array. Preserve the
// possible element types and length bounds without claiming positional rules.
func tupleSchema(t *typeExpr, resolve func(*typeExpr) *ir.Schema) *ir.Schema {
	minimum, maximum := 0, len(t.fields)
	s := &ir.Schema{Type: "array", MinItems: &minimum, MaxItems: &maximum}
	var parts []*ir.Schema
	for _, f := range t.fields {
		if f.required {
			minimum++
		}
		part := resolve(f.typ)
		if f.rest {
			s.MaxItems = nil
			if part != nil {
				part = part.Items
			}
		}
		if part == nil {
			part = &ir.Schema{Type: "any"}
		}
		if len(parts) == 0 || !reflect.DeepEqual(parts[len(parts)-1], part) {
			parts = append(parts, part)
		}
	}
	s.Items = ir.Union(parts)
	return s
}
