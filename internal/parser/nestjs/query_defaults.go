package nestjs

import (
	"strconv"
	"strings"
)

// Pipes execute from left to right, before the method's parameter initializer.
// A required parser rejects missing input before a subsequent default can run.
func (b *binding) applyQueryPipes(p reader) {
	p.next() // query key
	for p.take(",") {
		p.take("new")
		name := p.next()
		for p.take(".") {
			name = p.next()
		}
		var args reader
		if p.peek() == "(" {
			args = p.group()
		}
		switch name {
		case "DefaultValuePipe":
			b.optional = true
			b.defaultValue = scalarDefault(args)
			if b.typ == nil {
				switch b.defaultValue.(type) {
				case float64:
					b.typ = expr("number")
				case bool:
					b.typ = expr("boolean")
				}
			}
			return
		case "ParseIntPipe", "ParseBoolPipe", "ParseFloatPipe", "ParseUUIDPipe", "ParseArrayPipe":
			b.optional = args.option("optional").peek() == "true"
			if !b.optional {
				b.defaultValue = nil
				return
			}
		}
	}
}

// Do not export the first token of a dynamic expression as its entire value.
func scalarDefault(p reader) any {
	s := p.next()
	if s == "-" {
		s += p.next()
	}
	if numericDefault.MatchString(s) && p.take(".") {
		s += "." + p.next()
	}
	if p.peek() != "" && p.peek() != "," {
		return nil
	}
	switch {
	case s == "true", s == "false":
		return s == "true"
	case quoted(s) && !(s[0] == '`' && strings.Contains(s, "${")):
		return unquote(s)
	case numericDefault.MatchString(s):
		if n, err := strconv.ParseFloat(s, 64); err == nil {
			return n
		}
	}
	return nil
}
