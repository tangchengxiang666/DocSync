package gin

import (
	"go/ast"
	"maps"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

type formInputs struct {
	vars      map[string]bool
	fields    map[string]*ir.Schema
	multipart bool
}

func inputSchema(method string) *ir.Schema {
	text := &ir.Schema{Type: "string"}
	switch {
	case strings.HasSuffix(method, "Array"):
		return &ir.Schema{Type: "array", Items: text}
	case strings.HasSuffix(method, "Map"):
		return &ir.Schema{Type: "object", AdditionalProperties: text}
	case method == "FormFile":
		text.Format = "binary"
	}
	return text
}

// Track form, err := c.MultipartForm() and static form.File / form.Value
// keys. Access to the entire form alone does not reveal a field name.
func (f *formInputs) observe(n ast.Node) {
	switch x := n.(type) {
	case *ast.AssignStmt:
		if len(x.Rhs) != 1 || len(x.Lhs) == 0 {
			return
		}
		call, ok := x.Rhs[0].(*ast.CallExpr)
		if !ok {
			return
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "MultipartForm" {
			if id, ok := x.Lhs[0].(*ast.Ident); ok && id.Name != "_" {
				f.vars[id.Name] = true
			}
		}
	case *ast.IndexExpr:
		sel, ok := x.X.(*ast.SelectorExpr)
		if !ok || !f.vars[typeString(sel.X)] {
			return
		}
		if name := stringLit(x.Index); name != "" {
			switch sel.Sel.Name {
			case "Value":
				f.fields[name] = inputSchema("PostForm")
			case "File":
				f.fields[name] = inputSchema("FormFile")
			}
		}
	}
}

func (f *formInputs) read(method string, call *ast.CallExpr) {
	if method == "MultipartForm" || method == "FormFile" {
		f.multipart = true
	}
	if len(call.Args) > 0 {
		if name := stringLit(call.Args[0]); name != "" {
			f.fields[name] = inputSchema(method)
		}
	}
}

func (f *formInputs) apply(ep *ir.Endpoint) {
	if len(f.fields) == 0 && !f.multipart {
		return
	}
	if ep.RequestBody != nil {
		for name, field := range ep.RequestBody.Properties {
			if f.fields[name] == nil {
				f.fields[name] = field
			}
		}
	}
	ep.RequestBody = &ir.Schema{Type: "object", Properties: f.fields}
	ep.RequestContentType = "application/x-www-form-urlencoded"
	if f.multipart {
		ep.RequestContentType = "multipart/form-data"
	}
}

func (f *formInputs) bind(idx *fileIndex, call *ast.CallExpr, fn *ast.FuncDecl, ep *ir.Endpoint, method string) {
	if len(call.Args) == 0 {
		return
	}
	kind := "JSON"
	switch method {
	case "ShouldBindQuery", "BindQuery":
		kind = "Query"
	case "Bind", "ShouldBind":
		if ep.Method == "GET" {
			kind = "Query"
		} else {
			kind = "Auto"
		}
	case "ShouldBindWith", "MustBindWith":
		if len(call.Args) < 2 {
			return
		}
		binding := typeString(call.Args[1])
		kind = binding[strings.LastIndexByte(binding, '.')+1:]
	}
	tn := bindTargetType(call.Args[0])
	if v := bindIdent(call.Args[0]); v != "" {
		if declared := inferVarType(fn, v); declared != "" {
			tn = declared
		}
	}
	if tn == "" {
		return
	}
	sch := schemaFromTypeName(idx, tn, map[string]bool{}, 0)
	if sch == nil {
		return
	}
	if ti, _ := idx.lookupType(tn); ti != nil {
		if kind == "Auto" {
			for _, field := range ti.fields {
				if field.formTag != "" && field.jsonTag == "" {
					kind = "Form"
					break
				}
			}
		}
		// Different binders can assign different wire names to the same Go field.
		if kind == "JSON" || kind == "Auto" {
			// Read from the original names even if two JSON tags swap form keys.
			source := maps.Clone(sch.Properties)
			for _, field := range ti.fields {
				if field.jsonTag != "" && field.jsonTag != field.jsonName {
					delete(sch.Properties, field.jsonName)
				}
			}
			for _, field := range ti.fields {
				if field.jsonTag != "" && field.jsonTag != "-" && field.jsonTag != field.jsonName && source[field.jsonName] != nil {
					sch.Properties[field.jsonTag] = source[field.jsonName]
				}
			}
		}
	}
	switch kind {
	case "JSON", "Auto":
		ep.RequestBody = sch
	case "Query":
		ep.AppendQueryFields(sch.Properties)
	case "Form", "FormPost", "FormMultipart":
		f.multipart = f.multipart || kind == "FormMultipart"
		maps.Copy(f.fields, sch.Properties)
	case "Header":
		for name, prop := range sch.Properties {
			ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "header", Required: prop.Required, Schema: prop})
		}
	}
}
