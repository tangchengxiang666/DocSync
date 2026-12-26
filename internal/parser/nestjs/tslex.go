package nestjs

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Matching delimiters are indexed once. A method body, decorator call or
// nested object is a bounded sub-reader, so separators never escape its scope.
type token struct {
	text        string
	line, close int
}

type reader struct {
	tokens []token
	i      int
}

func lex(src string) reader {
	var tokens []token
	var stack []int
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		if c <= ' ' {
			if c == '\n' {
				line++
			}
			i++
			continue
		}
		if strings.HasPrefix(src[i:], "//") {
			n := strings.IndexByte(src[i:], '\n')
			if n < 0 {
				break
			}
			i += n
			continue
		}
		if strings.HasPrefix(src[i:], "/*") {
			n := strings.Index(src[i+2:], "*/")
			if n < 0 {
				break
			}
			line += strings.Count(src[i:i+n+4], "\n")
			i += n + 4
			continue
		}
		start, firstLine := i, line
		switch {
		case c == '/' && regexStart(tokens):
			i = regexEnd(src, i)
		case c == '\'' || c == '"' || c == '`':
			i++
			for i < len(src) {
				ch := src[i]
				i++
				if ch == '\\' && i < len(src) {
					i++
					continue
				}
				if ch == c {
					break
				}
			}
			line += strings.Count(src[start:i], "\n")
		case identByte(c) || c >= 128:
			for i < len(src) && (identByte(src[i]) || src[i] >= 128) {
				i++
			}
		case strings.HasPrefix(src[i:], "..."):
			i += 3
		case strings.HasPrefix(src[i:], "=>"):
			i += 2
		default:
			i++
		}
		v := src[start:i]
		switch v {
		case "(", "{", "[":
			stack = append(stack, len(tokens))
		case ")", "}", "]":
			if n := len(stack); n > 0 {
				open := stack[n-1]
				if (v == ")" && tokens[open].text == "(") || (v == "}" && tokens[open].text == "{") || (v == "]" && tokens[open].text == "[") {
					tokens[open].close = len(tokens)
					stack = stack[:n-1]
				}
			}
		}
		tokens = append(tokens, token{text: v, line: firstLine})
	}
	return reader{tokens: tokens}
}

// Delimiters in a regex literal (such as /\{/ or /[)]/) must not
// interfere with finding the end of a method or a decorator.
func regexStart(tokens []token) bool {
	if len(tokens) == 0 {
		return true
	}
	switch tokens[len(tokens)-1].text {
	case "=", ":", "(", ",", "[", "return", "=>", "!", "?", ";", "{":
		return true
	}
	return false
}

func regexEnd(src string, start int) int {
	inClass := false
	for i := start + 1; i < len(src); i++ {
		switch src[i] {
		case '\n', '\r':
			return start + 1
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '/':
			if !inClass {
				return i + 1
			}
		}
	}
	return start + 1
}

func identByte(c byte) bool {
	return c == '_' || c == '$' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
}

func identifier(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '_' || r == '$' || unicode.IsLetter(r)
}

func quoted(s string) bool {
	return len(s) >= 2 && (s[0] == '\'' || s[0] == '"' || s[0] == '`') && s[len(s)-1] == s[0]
}

func unquote(s string) string {
	if quoted(s) {
		return s[1 : len(s)-1]
	}
	return s
}

func (p reader) peek() string {
	if p.i >= len(p.tokens) {
		return ""
	}
	return p.tokens[p.i].text
}

func (p reader) line() int {
	if p.i >= len(p.tokens) {
		return 0
	}
	return p.tokens[p.i].line
}

func (p *reader) next() string {
	s := p.peek()
	if s != "" {
		p.i++
	}
	return s
}

func (p *reader) take(s string) bool {
	if p.peek() != s {
		return false
	}
	p.i++
	return true
}

func (p *reader) group() reader {
	if p.i >= len(p.tokens) {
		return reader{}
	}
	end := p.tokens[p.i].close
	if end <= p.i || end >= len(p.tokens) {
		p.i++
		return reader{}
	}
	inner := reader{tokens: p.tokens[:end], i: p.i + 1}
	p.i = end + 1
	return inner
}

func (p *reader) skipValue() {
	line := p.line()
	for p.peek() != "" && p.peek() != "," && p.peek() != ";" && p.line() == line {
		p.group()
	}
}

type decorator struct {
	name string
	args reader
	line int
}

type decorators []decorator

func (p *reader) decorators() decorators {
	var out decorators
	for p.peek() == "@" {
		d := decorator{line: p.line()}
		p.next()
		d.name = p.next()
		for p.take(".") {
			d.name = p.next()
		}
		if p.peek() == "(" {
			d.args = p.group()
		}
		out = append(out, d)
	}
	return out
}

func (ds decorators) find(name string) (reader, bool) {
	for _, d := range ds {
		if d.name == name {
			return d.args, true
		}
	}
	return reader{}, false
}

func (p reader) option(key string) reader {
	if p.peek() == "{" {
		p = p.group()
	}
	for p.peek() != "" {
		if unquote(p.peek()) == key {
			p.next()
			if p.take(":") {
				return p
			}
		} else {
			p.group()
		}
	}
	return reader{}
}
