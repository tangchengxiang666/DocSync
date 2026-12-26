package django

import (
	"regexp"

	"github.com/tangchengxiang666/DocSync/internal/ir"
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
	readOnlyField  = regexp.MustCompile(`(?:^|,)\s*read_only\s*=\s*True\b`)
	writeOnlyField = regexp.MustCompile(`(?:^|,)\s*write_only\s*=\s*True\b`)
)

func (s *serializer) add(name, kind, args string) {
	f := fieldSchema(kind, args)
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
