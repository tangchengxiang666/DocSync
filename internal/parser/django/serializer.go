package django

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

// Keep the input and output shapes separate, including their component
// names: an OpenAPI $ref may be reused by several methods of one ViewSet.
type serializer struct {
	input, output *ir.Schema
	directional   bool
	nested        bool
	fields        []serializerField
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
	optionalInput  = regexp.MustCompile(`(?:^|,)\s*(?:required\s*=\s*False\b|default\s*=)`)
)

var childField = regexp.MustCompile(`(?:^|,)\s*child\s*=\s*(?:\w+\.)*(\w*Field|\w*Serializer)\s*\(`)

// Return only the outer arguments for metadata such as read_only. A child
// field's options describe array elements, not the list itself.
func fieldSchema(kind, args string, depth int, resolve func(string) *ir.Schema) (*ir.Schema, string) {
	s := &ir.Schema{Type: "string"}
	switch {
	case kind == "ListField" || kind == "ListSerializer" || kind == "DictField":
		var child *ir.Schema
		if m := childField.FindStringSubmatchIndex(args); m != nil && depth < 32 {
			tail := args[m[1]:]
			if end := pathnorm.ConstraintEnd(tail, '(', ')'); end >= 0 {
				child, _ = fieldSchema(args[m[2]:m[3]], tail[:end], depth+1, resolve)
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
	case strings.HasSuffix(kind, "Serializer"):
		s = resolve(kind)
		if s == nil {
			s = &ir.Schema{Type: "object"}
		}
		if manyField.MatchString(args) {
			s = &ir.Schema{Type: "array", Items: s}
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

type serializerField struct{ name, kind, args string }

var manyField = regexp.MustCompile(`(?:^|,)\s*many\s*=\s*True\b`)

func (s *serializer) add(name, kind, args string) {
	if kind != "HiddenField" {
		s.fields = append(s.fields, serializerField{name, kind, args})
	}
}

// Index first so forward references and fields in other modules can resolve.
// Resolve input and output independently to keep nested secrets out of responses.
func resolveSerializers(all map[string]*serializer, dirty map[string]bool) {
	active := map[string]bool{}
	done := map[string]bool{}
	var build func(string, int)
	build = func(name string, depth int) {
		s := all[name]
		if s == nil || done[name] || active[name] || depth >= 32 {
			return
		}
		active[name] = true
		for _, f := range s.fields {
			resolve := func(child string) *ir.Schema {
				s.nested = true
				build(child, depth+1)
				dirty[name] = dirty[name] || dirty[child]
				if done[child] {
					return cloneSch(all[child].input)
				}
				return nil
			}
			input, args := fieldSchema(f.kind, f.args, 0, resolve)
			readOnly := readOnlyField.MatchString(args) || f.kind == "ReadOnlyField" || f.kind == "SerializerMethodField"
			writeOnly := writeOnlyField.MatchString(args)
			s.directional = s.directional || readOnly || writeOnly
			if !readOnly {
				// DRF requires declared writable fields unless a default or an
				// explicit required=False makes omission valid. Null is a value.
				input.Required = !optionalInput.MatchString(args)
				s.input.Properties[f.name] = input
			}
			if !writeOnly {
				output, _ := fieldSchema(f.kind, f.args, 0, func(child string) *ir.Schema {
					if done[child] {
						return cloneSch(all[child].output)
					}
					return nil
				})
				s.output.Properties[f.name] = output
			}
		}
		if s.directional || s.nested {
			s.input.Name += "Request"
		}
		done[name] = true
		delete(active, name)
	}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		build(name, 0)
	}
}

// DRF checks root.partial even inside a child serializer. Clone each level
// before relaxing required fields so the PUT and POST components stay strict.
func partialInput(s *ir.Schema) *ir.Schema {
	if s == nil {
		return nil
	}
	out := *s
	out.Required = false
	if out.Name != "" {
		out.Name += "Partial"
	}
	out.Items = partialInput(s.Items)
	out.AdditionalProperties = partialInput(s.AdditionalProperties)
	if len(s.Properties) > 0 {
		out.Properties = make(map[string]*ir.Schema, len(s.Properties))
		for key, prop := range s.Properties {
			out.Properties[key] = partialInput(prop)
		}
	}
	return &out
}

type serializerUse struct {
	standard, list, partial bool
}

func (s *serializer) bind(ep *ir.Endpoint, use serializerUse) {
	if ep.Method == "DELETE" {
		if use.standard {
			httpstatus.Set(ep, "204", nil)
		}
		return
	}
	if s == nil {
		return
	}
	if methodAllowsBody(ep.Method) {
		if use.partial {
			ep.RequestBody = partialInput(s.input)
		} else {
			ep.RequestBody = cloneSch(s.input)
		}
	}
	// DRF's standard mixins return serializer.data even when input and
	// output fields are identical. Do not assume that for a custom handler.
	if !use.standard && !s.directional && !s.nested {
		return
	}
	if len(s.output.Properties) == 0 && !s.directional {
		return
	}
	out := cloneSch(s.output)
	if use.list {
		out = &ir.Schema{Type: "array", Items: out}
	}
	code := "200"
	if ep.Method == "POST" {
		code = "201"
	}
	httpstatus.Set(ep, code, out)
}
