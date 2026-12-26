package django

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

// Keep the input and output shapes separate, including their component
// names: an OpenAPI $ref may be reused by several methods of one ViewSet.
type serializer struct {
	input, output *ir.Schema
	directional   bool
}

func newSerializer(name string) *serializer {
	object := func(suffix string) *ir.Schema {
		return &ir.Schema{Name: name + suffix, Type: "object", Properties: map[string]*ir.Schema{}}
	}
	return &serializer{input: object(""), output: object("Response")}
}

var (
	choiceList     = regexp.MustCompile(`\bchoices\s*=\s*[\[(]([^()\[\]]*)[\])]`)
	quotedChoice   = regexp.MustCompile(`['"]([^'"]*)['"]`)
	readOnlyField  = regexp.MustCompile(`(?:^|,)\s*read_only\s*=\s*True\b`)
	writeOnlyField = regexp.MustCompile(`(?:^|,)\s*write_only\s*=\s*True\b`)
)

var childField = regexp.MustCompile(`(?:^|,)\s*child\s*=\s*(?:\w+\.)*(\w*Field|ListSerializer)\s*\(`)

// Return only the outer arguments for metadata such as read_only. A child
// field's options describe array elements, not the list itself.
func fieldSchema(kind, args string, depth int) (*ir.Schema, string) {
	s := &ir.Schema{Type: "string"}
	switch {
	case kind == "ListField" || kind == "ListSerializer" || kind == "DictField":
		var child *ir.Schema
		if m := childField.FindStringSubmatchIndex(args); m != nil && depth < 32 {
			tail := args[m[1]:]
			if end := pathnorm.ConstraintEnd(tail, '(', ')'); end >= 0 {
				child, _ = fieldSchema(args[m[2]:m[3]], tail[:end], depth+1)
				args = args[:m[0]] + tail[end+1:]
			}
		}
		if kind == "DictField" {
			s.Type = "object"
			s.AdditionalProperties = child
		} else {
			if child == nil {
				child = &ir.Schema{Type: "any"}
			}
			s.Type = "array"
			s.Items = child
		}
	case kind == "MultipleChoiceField":
		s.Type = "array"
		s.Items = &ir.Schema{Type: "string"}
		if m := choiceList.FindStringSubmatch(args); m != nil {
			for _, item := range quotedChoice.FindAllStringSubmatch(m[1], -1) {
				s.Items.Enum = append(s.Items.Enum, item[1])
			}
		}
	case strings.Contains(kind, "Integer"):
		s.Type = "integer"
	case strings.Contains(kind, "Boolean"):
		s.Type = "boolean"
	case strings.Contains(kind, "Decimal"), strings.Contains(kind, "Float"):
		s.Type = "number"
	}
	compact := strings.ReplaceAll(args, " ", "")
	s.Required = strings.Contains(compact, "required=True")
	s.Nullable = strings.Contains(compact, "allow_null=True")
	return s, args
}

func (s *serializer) add(name, kind, args string) {
	f, args := fieldSchema(kind, args, 0)
	readOnly := readOnlyField.MatchString(args) || kind == "ReadOnlyField" || kind == "SerializerMethodField"
	writeOnly := writeOnlyField.MatchString(args)
	s.directional = s.directional || readOnly || writeOnly
	if !readOnly {
		s.input.Properties[name] = f
	}
	if !writeOnly {
		s.output.Properties[name] = f
	}
}

func (s *serializer) bind(ep *ir.Endpoint, list bool) {
	if s == nil {
		return
	}
	if methodAllowsBody(ep.Method) {
		ep.RequestBody = cloneSch(s.input)
		if s.directional {
			ep.RequestBody.Name += "Request"
		}
	}
	// An undirected serializer alone is not evidence of a response body.
	// Keep request-only contracts unchanged when no output intent is declared.
	if !s.directional || ep.Method == "DELETE" || len(s.output.Properties) == 0 {
		return
	}
	out := cloneSch(s.output)
	if list {
		out = &ir.Schema{Type: "array", Items: out}
	}
	code := "200"
	if ep.Method == "POST" {
		code = "201"
	}
	ep.Responses = map[string]*ir.Schema{code: out}
}
