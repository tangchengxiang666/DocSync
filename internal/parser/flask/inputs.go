package flask

import (
	"cmp"
	"maps"
	"regexp"
	"slices"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Skip comments and quoted examples before looking for a literal lookup.
// Require the argument boundary so get("prefix" + key) stays dynamic.
const (
	pythonText = `#[^\n]*|(?s:""".*?"""|'''.*?''')|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'`
	inputKey   = `("[^"\n\\]+"|'[^'\n\\]+')`
)

var requestRead = regexp.MustCompile(pythonText + `|(?:\brequest\.(args|headers|cookies|form|files|json|get_json\([^()]*\))|\bdata)\s*` +
	`(?:\.\s*(getlist|get)\s*\(\s*` + inputKey + `\s*[,)]|\[\s*` + inputKey + `\s*\])`)

var parameterLocations = map[string]string{"args": "query", "headers": "header", "cookies": "cookie"}

// Multiple reads describe a single field. Keep multi-value and file semantics
// regardless of whether a scalar fallback is read first or last.
func inputSchema(previous *ir.Schema, list, file bool) *ir.Schema {
	if previous != nil && previous.Type == "array" {
		list, previous = true, previous.Items
	}
	value := &ir.Schema{Type: "string"}
	if file || previous != nil && previous.Format == "binary" {
		value.Format = "binary"
	}
	if list {
		return &ir.Schema{Type: "array", Items: value}
	}
	return value
}

func bindRequest(ep *ir.Endpoint, block string) {
	params := map[string]ir.Parameter{}
	form, json := map[string]*ir.Schema{}, map[string]*ir.Schema{}
	multipart, required := false, false
	for _, m := range requestRead.FindAllStringSubmatch(block, -1) {
		source, getter, key := m[1], m[2], cmp.Or(m[3], m[4])
		if key == "" {
			continue // comment or string
		}
		name := key[1 : len(key)-1]
		list := getter == "getlist"
		if in, ok := parameterLocations[source]; ok {
			if in == "header" && ir.IsReservedHeader(name) {
				continue
			}
			p := ir.Parameter{Name: name, In: in}
			prev := params[p.Key()]
			p.Name = cmp.Or(prev.Name, name)
			p.Schema = inputSchema(prev.Schema, list, false)
			params[p.Key()] = p
		} else if source == "form" || source == "files" {
			// get and getlist tolerate missing keys. Indexing does not.
			prev := form[name]
			field := inputSchema(prev, list, source == "files")
			field.Required = getter == "" || prev != nil && prev.Required
			form[name] = field
			required = required || field.Required
			multipart = multipart || source == "files"
		} else { // request.json, request.get_json(), or data
			json[name] = &ir.Schema{Type: "string"}
		}
	}
	for _, key := range slices.Sorted(maps.Keys(params)) {
		ep.Parameters = append(ep.Parameters, params[key])
	}
	if ep.Method != "POST" && ep.Method != "PUT" && ep.Method != "PATCH" {
		return
	}
	if len(form) > 0 {
		ep.RequestBody = &ir.Schema{Type: "object", Properties: form}
		ep.RequestBodyRequired = &required
		ep.RequestContentType = "application/x-www-form-urlencoded"
		if multipart {
			ep.RequestContentType = "multipart/form-data"
		}
	} else if len(json) > 0 {
		ep.RequestBody = &ir.Schema{Type: "object", Properties: json}
	}
}
