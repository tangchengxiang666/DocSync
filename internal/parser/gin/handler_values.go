package gin

import (
	"go/ast"
	"maps"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Follow local bindings only inside their lexical scope. Matching selectors
// by name alone makes unrelated Param, Query and Error methods look like Gin.
type handlerValue struct {
	context, isError bool
	schema           *ir.Schema
}

type handlerValues map[string]handlerValue

func inspectHandler(idx *fileIndex, fn *ast.FuncDecl, visit func(ast.Node, handlerValues)) {
	values := handlerValues{}
	if fn.Type != nil && fn.Type.Params != nil {
		for _, p := range fn.Type.Params.List {
			typ := typeString(p.Type)
			for _, id := range p.Names {
				values[id.Name] = handlerValue{context: strings.HasSuffix(typ, ".Context") || typ == "*Context", isError: typ == "error"}
			}
		}
	}
	var walk func(ast.Node, handlerValues)
	walk = func(root ast.Node, local handlerValues) {
		ast.Inspect(root, func(n ast.Node) bool {
			if n == nil {
				return false
			}
			switch st := n.(type) {
			case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.CaseClause:
				if n != root {
					walk(n, maps.Clone(local))
					return false
				}
			case *ast.AssignStmt:
				for i, x := range st.Lhs {
					if id, ok := x.(*ast.Ident); ok {
						local.assign(idx, fn, id.Name, "", st.Rhs, i)
					}
				}
			case *ast.ValueSpec:
				for i, id := range st.Names {
					local.assign(idx, fn, id.Name, typeString(st.Type), st.Values, i)
				}
			}
			visit(n, local)
			return true
		})
	}
	walk(fn.Body, values)
}

func (v handlerValues) assign(idx *fileIndex, fn *ast.FuncDecl, name, typ string, rhs []ast.Expr, i int) {
	if name == "_" {
		return
	}
	value := handlerValue{isError: typ == "error"}
	if i < len(rhs) {
		switch e := rhs[i].(type) {
		case *ast.Ident:
			if src, ok := v[e.Name]; ok {
				value = src
			}
		case *ast.CallExpr:
			value.schema = v.call(e)
			value.isError = value.isError || errorConstructor(e) || name == "err" || strings.HasSuffix(name, "Err")
		case *ast.CompositeLit:
			if isGinH(e) {
				value.schema = mapLiteralSchema(idx, e, fn, v)
			}
		}
	} else if len(rhs) == 1 && typ == "" {
		value.isError = name == "err" || strings.HasSuffix(name, "Err")
	}
	v[name] = value
}

func errorConstructor(e ast.Expr) bool {
	if ctor, ok := e.(*ast.CallExpr); ok {
		switch typeString(ctor.Fun) {
		case "errors.New", "errors.Join", "fmt.Errorf":
			return true
		}
	}
	return false
}

func (v handlerValues) call(call *ast.CallExpr) *ir.Schema {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	name := typeString(sel.X)
	receiver, known := v[name]
	if sel.Sel.Name == "Error" && len(call.Args) == 0 && (receiver.isError || !known && name == "err" || errorConstructor(sel.X)) {
		return &ir.Schema{Type: "string"}
	}
	if !receiver.context {
		return nil
	}
	switch name := sel.Sel.Name; name {
	case "Param", "Query", "DefaultQuery", "GetHeader", "PostForm", "DefaultPostForm",
		"ClientIP", "FullPath", "ContentType", "GetString", "QueryArray", "PostFormArray", "QueryMap", "PostFormMap",
		"GetQuery", "GetPostForm", "GetQueryArray", "GetPostFormArray", "GetQueryMap", "GetPostFormMap", "Cookie":
		return inputSchema(name)
	}
	return nil
}
