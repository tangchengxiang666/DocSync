package gin

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/affected"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

const maxTypeDepth = 64

// Parser extracts Gin HTTP routes from Go source via go/ast.
type Parser struct{}

func New() *Parser { return &Parser{} }

type structField struct {
	name                        string
	jsonName                    string
	jsonTag, formTag, headerTag string
	omit                        bool
	required                    bool
	typ                         string
	doc                         string
	embed                       bool
}

type typeInfo struct {
	name       string
	typeParams []string
	fields     []structField
	file       string
}

type routerVar struct {
	prefix string
	isGin  bool
}

func (p *Parser) Parse(srcDir string) (*ir.Contract, error) {
	idx, routes, err := p.scan(srcDir)
	if err != nil {
		return nil, err
	}
	eps := p.materialize(idx, routes)
	return &ir.Contract{Endpoints: eps}, nil
}

func (p *Parser) ParseChanged(srcDir string, changedFiles []string) (*ir.Contract, error) {
	dset, err := pathnorm.DirtySet(srcDir, changedFiles, ".go")
	if err != nil {
		return nil, err
	}
	if len(dset) == 0 {
		return &ir.Contract{}, nil
	}
	idx, routes, err := p.scan(srcDir)
	if err != nil {
		return nil, err
	}
	var picked []rawRoute
	for _, r := range routes {
		if dset[pathnorm.FileKey(r.file)] || routeAffected(idx, r, dset) {
			picked = append(picked, r)
		}
	}
	eps := p.materialize(idx, picked)
	return &ir.Contract{Endpoints: eps}, nil
}

type rawRoute struct {
	method  string
	path    string
	handler string
	file    string
	line    int
	fnLit   *ast.FuncLit
}

type fileIndex struct {
	fset     *token.FileSet
	packages map[string]*pkgIndex
	srcDir   string
}

type pkgIndex struct {
	types   map[string]*typeInfo
	funcs   map[string]*ast.FuncDecl
	methods map[string]*ast.FuncDecl // recv.Type.method
	imports map[string]string
	path    string
	pkgKey  string
}

func (p *Parser) scan(srcDir string) (*fileIndex, []rawRoute, error) {
	srcDir, err := pathnorm.AbsNorm(srcDir)
	if err != nil {
		return nil, nil, err
	}
	fset := token.NewFileSet()
	idx := &fileIndex{fset: fset, packages: map[string]*pkgIndex{}, srcDir: srcDir}
	var routes []rawRoute
	err = filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			if info != nil && info.IsDir() && (info.Name() == "vendor" || info.Name() == ".git") {
				return filepath.SkipDir
			}
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		pkgs, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return nil
		}
		path = pathnorm.FileKey(path)
		pkgName := pkgs.Name.Name + "@" + filepath.Dir(path)
		pi := idx.packages[pkgName]
		if pi == nil {
			pi = &pkgIndex{types: map[string]*typeInfo{}, funcs: map[string]*ast.FuncDecl{}, methods: map[string]*ast.FuncDecl{}, imports: importMap(pkgs), path: filepath.Dir(path), pkgKey: pkgName}
			idx.packages[pkgName] = pi
		}
		collectTypes(pkgs, path, pi)
		imports := importMap(pkgs)
		for _, d := range pkgs.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if fn.Recv == nil {
				pi.funcs[fn.Name.Name] = fn
			} else if len(fn.Recv.List) > 0 {
				recv := recvTypeName(fn.Recv.List[0].Type)
				key := recv + "." + fn.Name.Name
				pi.methods[key] = fn
			}
			routes = append(routes, extractRoutesFromFunc(fset, path, fn, imports)...)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return idx, routes, nil
}

func extractRoutesFromFunc(fset *token.FileSet, path string, fn *ast.FuncDecl, imports map[string]string) []rawRoute {
	if fn.Body == nil {
		return nil
	}
	routers := map[string]routerVar{}
	recvMap := map[string]string{}
	for _, p := range fn.Type.Params.List {
		ty := typeString(p.Type)
		if strings.Contains(ty, "gin.Engine") || strings.Contains(ty, "gin.RouterGroup") || strings.Contains(ty, "gin.IRouter") || strings.Contains(ty, "gin.IRoutes") {
			for _, n := range p.Names {
				routers[n.Name] = routerVar{prefix: "", isGin: true}
			}
		}
	}
	var routes []rawRoute
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.AssignStmt:
			for i, rhs := range node.Rhs {
				if call, ok := rhs.(*ast.CallExpr); ok {
					if isGinEngineCtor(call) {
						if i < len(node.Lhs) {
							if id, ok := node.Lhs[i].(*ast.Ident); ok {
								routers[id.Name] = routerVar{prefix: "", isGin: true}
							}
						}
					}
				}
				if i < len(node.Lhs) {
					recordReceiverType(node.Lhs[i], rhs, recvMap)
				}
				processRouteCall(fset, path, node, i, rhs, routers, recvMap, imports, &routes)
			}
		case *ast.ExprStmt:
			if call, ok := node.X.(*ast.CallExpr); ok {
				processRouteCall(fset, path, nil, 0, call, routers, recvMap, imports, &routes)
			}
		}
		return true
	})
	return routes
}

func processRouteCall(fset *token.FileSet, path string, assign *ast.AssignStmt, rhsIdx int, rhs ast.Expr, routers map[string]routerVar, recvMap map[string]string, imports map[string]string, routes *[]rawRoute) {
	for _, call := range flattenCalls(rhs) {
		if grp, lhs := parseGroupCall(call, routers); grp != nil {
			if lhs == "" && assign != nil && rhsIdx < len(assign.Lhs) {
				lhs = exprName(assign.Lhs[rhsIdx])
			}
			if lhs != "" {
				routers[lhs] = *grp
			}
			continue
		}
		methods, full := parseRouteCall(call, routers, imports)
		if len(methods) == 0 {
			continue
		}
		handler := call.Args[len(call.Args)-1]
		route := rawRoute{file: path, line: fset.Position(call.Pos()).Line, path: full}
		route.fnLit, _ = handler.(*ast.FuncLit)
		if h := handlerName(handler); h != "" {
			route.handler = resolveHandlerName(h, recvMap)
		}
		for _, method := range methods {
			route.method = method
			*routes = append(*routes, route)
		}
	}
}

func flattenCalls(e ast.Expr) []*ast.CallExpr {
	var out []*ast.CallExpr
	for {
		call, ok := e.(*ast.CallExpr)
		if !ok {
			break
		}
		out = append([]*ast.CallExpr{call}, out...)
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			break
		}
		e = sel.X
	}
	return out
}

func parseGroupCall(call *ast.CallExpr, routers map[string]routerVar) (*routerVar, string) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Group" {
		return nil, ""
	}
	base, ok := routerForExpr(sel.X, routers)
	if !ok {
		return nil, ""
	}
	prefix := ""
	if len(call.Args) > 0 {
		prefix = stringLit(call.Args[0])
	}
	gv := routerVar{prefix: ir.JoinPaths(base.prefix, prefix), isGin: true}
	return &gv, ""
}

func routerForExpr(e ast.Expr, routers map[string]routerVar) (routerVar, bool) {
	if call, ok := e.(*ast.CallExpr); ok {
		if grp, _ := parseGroupCall(call, routers); grp != nil {
			return *grp, true
		}
	}
	if id, ok := e.(*ast.Ident); ok {
		rv, ok := routers[id.Name]
		return rv, ok
	}
	return routerVar{}, false
}

// Only the operations defined by OpenAPI 3.0 can be written to a Path Item.
var openAPIMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD", "TRACE"}

func parseRouteCall(call *ast.CallExpr, routers map[string]routerVar, imports map[string]string) ([]string, string) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) < 2 {
		return nil, ""
	}
	rv, ok := routerForExpr(sel.X, routers)
	if !ok {
		return nil, ""
	}
	method := strings.ToUpper(sel.Sel.Name)
	var methods []string
	pathArg := 0
	switch method {
	case "ANY":
		methods = openAPIMethods
	case "MATCH", "HANDLE":
		if len(call.Args) < 3 {
			return nil, ""
		}
		pathArg = 1
		values := call.Args[:1]
		if method == "MATCH" {
			list, ok := call.Args[0].(*ast.CompositeLit)
			if !ok {
				return nil, ""
			}
			values = list.Elts
		}
		for _, v := range values {
			m := strings.ToUpper(stringLit(v))
			if field, ok := v.(*ast.SelectorExpr); ok && imports[exprName(field.X)] == "net/http" && strings.HasPrefix(field.Sel.Name, "Method") {
				m = strings.ToUpper(strings.TrimPrefix(field.Sel.Name, "Method"))
			}
			if slices.Contains(openAPIMethods, m) {
				methods = append(methods, m)
			}
		}
	default:
		if !slices.Contains(openAPIMethods, method) {
			return nil, ""
		}
		methods = []string{method}
	}
	return methods, ginPathToOpenAPI(ir.JoinPaths(rv.prefix, stringLit(call.Args[pathArg])))
}

func isGinEngineCtor(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	if sel.Sel.Name != "Default" && sel.Sel.Name != "New" {
		return false
	}
	if id, ok := sel.X.(*ast.Ident); ok && id.Name == "gin" {
		return true
	}
	return strings.HasSuffix(exprName(sel.X), "gin")
}

func (p *Parser) materialize(idx *fileIndex, routes []rawRoute) []ir.Endpoint {
	var eps []ir.Endpoint
	seen := map[string]bool{}
	for _, r := range routes {
		if r.method == "" || r.path == "" {
			continue
		}
		key := r.method + " " + r.path
		if seen[key] {
			continue
		}
		seen[key] = true
		ep := ir.Endpoint{
			Method:     strings.ToUpper(r.method),
			Path:       ir.NormalizeHTTPPath(r.path),
			SourceFile: r.file,
			Line:       r.line,
		}
		ep.MethodName = r.handler
		if i := strings.LastIndexByte(r.handler, '.'); i >= 0 {
			ep.Controller, ep.MethodName = r.handler[:i], r.handler[i+1:]
		}
		if r.fnLit != nil {
			extractHandlerContract(idx, &ast.FuncDecl{Body: r.fnLit.Body, Type: r.fnLit.Type}, &ep)
		} else if fn := findHandler(idx, r.handler); fn != nil && fn.Body != nil {
			extractHandlerContract(idx, fn, &ep)
		}
		if len(ep.Responses) == 0 {
			httpstatus.Set(&ep, "200", &ir.Schema{Type: "object"})
		}
		ep.EnsurePathParams()
		sortParams(&ep)
		eps = append(eps, ep)
	}
	sort.Slice(eps, func(i, j int) bool {
		if eps[i].Path != eps[j].Path {
			return eps[i].Path < eps[j].Path
		}
		return eps[i].Method < eps[j].Method
	})
	return eps
}

func recordReceiverType(lhs ast.Expr, rhs ast.Expr, recvMap map[string]string) {
	id, ok := lhs.(*ast.Ident)
	if !ok {
		return
	}
	switch r := rhs.(type) {
	case *ast.UnaryExpr:
		if r.Op == token.AND {
			if cl, ok := r.X.(*ast.CompositeLit); ok {
				recvMap[id.Name] = strings.TrimPrefix(typeString(cl.Type), "*")
			}
		}
	case *ast.CompositeLit:
		recvMap[id.Name] = strings.TrimPrefix(typeString(r.Type), "*")
	}
}

func resolveHandlerName(name string, recvMap map[string]string) string {
	if !strings.Contains(name, ".") {
		return name
	}
	parts := strings.SplitN(name, ".", 2)
	if rt, ok := recvMap[parts[0]]; ok {
		return rt + "." + parts[1]
	}
	return name
}

func findHandler(idx *fileIndex, name string) *ast.FuncDecl {
	if name == "" {
		return nil
	}
	if strings.Contains(name, ".") {
		parts := strings.SplitN(name, ".", 2)
		for _, pi := range idx.packages {
			if fn := pi.methods[parts[0]+"."+parts[1]]; fn != nil {
				return fn
			}
			if fn := pi.methods["*"+parts[0]+"."+parts[1]]; fn != nil {
				return fn
			}
		}
	}
	for _, pi := range idx.packages {
		if fn := pi.funcs[name]; fn != nil {
			return fn
		}
	}
	return nil
}

func extractHandlerContract(idx *fileIndex, fn *ast.FuncDecl, ep *ir.Endpoint) {
	forms := formInputs{vars: map[string]bool{}, fields: map[string]*ir.Schema{}}
	inspectHandler(idx, fn, func(n ast.Node, values handlerValues) {
		forms.observe(n)
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !values[typeString(sel.X)].context {
			return
		}
		switch sel.Sel.Name {
		case "ShouldBindJSON", "BindJSON", "ShouldBind", "Bind", "ShouldBindWith", "MustBindWith", "ShouldBindQuery", "BindQuery", "BindHeader", "ShouldBindHeader":
			forms.bind(idx, call, fn, ep, sel.Sel.Name)
		case "FormFile", "MultipartForm", "PostForm", "DefaultPostForm", "GetPostForm", "PostFormArray", "GetPostFormArray", "PostFormMap", "GetPostFormMap":
			forms.read(sel.Sel.Name, call)
		case "Query", "DefaultQuery", "GetQuery", "QueryArray", "GetQueryArray", "QueryMap", "GetQueryMap", "Cookie":
			if len(call.Args) > 0 {
				if name := stringLit(call.Args[0]); name != "" {
					p := ir.Parameter{Name: name, In: "query", Schema: inputSchema(sel.Sel.Name)}
					if sel.Sel.Name == "Cookie" {
						p.In = "cookie"
					}
					if p.Schema.Type == "object" {
						p.Style = "deepObject"
					}
					ep.Parameters = append(ep.Parameters, p)
				}
			}
		case "Param":
			if len(call.Args) > 0 {
				name := stringLit(call.Args[0])
				ep.Parameters = append(ep.Parameters, ir.Parameter{Name: name, In: "path", Required: true, Schema: &ir.Schema{Type: "string"}})
			}
		case "GetHeader":
			if len(call.Args) > 0 {
				name := stringLit(call.Args[0])
				addHeader(ep, ir.Parameter{Name: name, In: "header", Schema: &ir.Schema{Type: "string"}})
			}
		case "Status", "AbortWithStatus":
			if len(call.Args) == 1 {
				httpstatus.Set(ep, statusCode(call.Args[0]), nil)
			}
		case "Redirect":
			if len(call.Args) == 2 {
				// A redirect carries a Location header, not a JSON response model.
				httpstatus.Set(ep, statusCode(call.Args[0]), nil)
			}
		case "JSON", "PureJSON", "IndentedJSON", "SecureJSON", "AsciiJSON", "AbortWithStatusJSON":
			if len(call.Args) >= 2 {
				code := statusCode(call.Args[0])
				sch := literalSchema(idx, fn, call.Args[1], values)
				httpstatus.Set(ep, code, sch)
			}
		}
	})
	forms.apply(ep)
}

func isGinH(cl *ast.CompositeLit) bool {
	if sel, ok := cl.Type.(*ast.SelectorExpr); ok && sel.Sel.Name == "H" {
		return true
	}
	if id, ok := cl.Type.(*ast.Ident); ok && id.Name == "H" {
		return true
	}
	return false
}

func collectTypes(f *ast.File, path string, pi *pkgIndex) {
	for _, d := range f.Decls {
		gen, ok := d.(*ast.GenDecl)
		if !ok || gen.Tok != token.TYPE {
			continue
		}
		for _, spec := range gen.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			ti := &typeInfo{name: ts.Name.Name, file: path}
			if ts.TypeParams != nil {
				for _, fp := range ts.TypeParams.List {
					if len(fp.Names) > 0 {
						ti.typeParams = append(ti.typeParams, fp.Names[0].Name)
					}
				}
			}
			for _, fld := range st.Fields.List {
				sf := structField{typ: typeString(fld.Type)}
				if fld.Doc != nil {
					sf.doc = strings.TrimSpace(fld.Doc.Text())
				}
				if sf.doc == "" && fld.Comment != nil {
					sf.doc = strings.TrimSpace(fld.Comment.Text())
				}
				if len(fld.Names) == 0 {
					sf.embed = true
					sf.name = sf.typ
				} else {
					sf.name = fld.Names[0].Name
				}
				if fld.Tag != nil {
					tag := strings.Trim(fld.Tag.Value, "`")
					sf.jsonName, sf.omit, sf.required = parseStructTag(tag, sf.name)
					sf.jsonTag, _, _ = strings.Cut(reflect.StructTag(tag).Get("json"), ",")
					sf.headerTag, _, _ = strings.Cut(reflect.StructTag(tag).Get("header"), ",")
					sf.formTag, _, _ = strings.Cut(reflect.StructTag(tag).Get("form"), ",")
				} else {
					sf.jsonName = sf.name
				}
				ti.fields = append(ti.fields, sf)
			}
			pi.types[ts.Name.Name] = ti
		}
	}
}

func (idx *fileIndex) lookupType(name string) (*typeInfo, *pkgIndex) {
	if idx == nil {
		return nil, nil
	}
	name = strings.TrimPrefix(strings.TrimSpace(name), "*")
	if i := strings.LastIndex(name, "."); i >= 0 {
		name = name[i+1:]
	}
	for _, pi := range idx.packages {
		if ti, ok := pi.types[name]; ok {
			return ti, pi
		}
	}
	return nil, nil
}

func schemaFromTypeName(idx *fileIndex, name string, visited map[string]bool, depth int) *ir.Schema {
	if depth > maxTypeDepth || name == "" {
		return nil
	}
	name = strings.TrimPrefix(name, "*")
	if strings.HasPrefix(name, "map[") {
		if _, value, ok := strings.Cut(name, "]"); ok {
			return &ir.Schema{Type: "object", AdditionalProperties: schemaFromTypeName(idx, value, visited, depth+1)}
		}
	}
	if strings.HasPrefix(name, "[]") {
		inner := schemaFromTypeName(idx, strings.TrimPrefix(name, "[]"), visited, depth+1)
		return &ir.Schema{Type: "array", Items: inner}
	}
	if base, args, ok := splitGenericInst(name); ok {
		if len(args) == 1 && (base == "Result" || base == "Optional") {
			return schemaFromTypeName(idx, args[0], visited, depth+1)
		}
		if ti, pi := idx.lookupType(base); ti != nil && len(ti.typeParams) > 0 && len(args) == len(ti.typeParams) {
			subst := map[string]string{}
			for i, p := range ti.typeParams {
				subst[p] = args[i]
			}
			return structToSchemaSubst(idx, pi, ti, subst, visited, depth)
		}
		name = base
	}
	if ti, pi := idx.lookupType(name); ti != nil {
		return structToSchema(idx, pi, ti, visited, depth)
	}
	return primitiveSchema(name)
}

func splitGenericInst(name string) (base string, args []string, ok bool) {
	i := strings.Index(name, "[")
	if i <= 0 || !strings.HasSuffix(name, "]") {
		return "", nil, false
	}
	base = name[:i]
	inner := name[i+1 : len(name)-1]
	args = splitGenericArgs(inner)
	return base, args, true
}

func splitGenericArgs(inner string) []string {
	var args []string
	depth := 0
	start := 0
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(inner[start:i]))
				start = i + 1
			}
		}
	}
	if start < len(inner) {
		args = append(args, strings.TrimSpace(inner[start:]))
	}
	return args
}

func structToSchemaSubst(idx *fileIndex, pi *pkgIndex, ti *typeInfo, subst map[string]string, visited map[string]bool, depth int) *ir.Schema {
	sub := &typeInfo{name: ti.name, file: ti.file, typeParams: ti.typeParams}
	for _, f := range ti.fields {
		ft := f.typ
		for p, v := range subst {
			ft = strings.ReplaceAll(ft, p, v)
		}
		sub.fields = append(sub.fields, structField{
			name: f.name, jsonName: f.jsonName, omit: f.omit, required: f.required, typ: ft, embed: f.embed,
		})
	}
	return structToSchema(idx, pi, sub, visited, depth)
}

func structToSchema(idx *fileIndex, pi *pkgIndex, ti *typeInfo, visited map[string]bool, depth int) *ir.Schema {
	if visited[ti.name] {
		return &ir.Schema{Type: "object"}
	}
	visited[ti.name] = true
	defer delete(visited, ti.name)
	out := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
	if len(ti.typeParams) == 0 && ti.name != "" {
		out.Name = ti.name
	}
	for _, f := range ti.fields {
		if f.omit || (!f.embed && f.jsonName == "" && f.name != "") {
			if strings.HasPrefix(f.jsonName, "-") {
				continue
			}
		}
		if f.jsonName == "-" {
			continue
		}
		if f.embed {
			if emb := schemaFromTypeName(idx, f.typ, visited, depth+1); emb != nil && emb.Properties != nil {
				for k, v := range emb.Properties {
					out.Properties[k] = v
				}
			}
			continue
		}
		key := f.jsonName
		if key == "" {
			key = f.name
		}
		if len(f.name) > 0 && !ast.IsExported(f.name) {
			continue
		}
		prop := schemaFromTypeName(idx, f.typ, visited, depth+1)
		if prop == nil {
			prop = primitiveSchema(f.typ)
		}
		prop.Required = f.required
		if f.doc != "" && prop.Description == "" {
			prop.Description = f.doc
		}
		out.Properties[key] = prop
	}
	return out
}

func schemaFromExpr(idx *fileIndex, ex ast.Expr, visited map[string]bool, depth int) *ir.Schema {
	switch e := ex.(type) {
	case *ast.Ident:
		return schemaFromTypeName(idx, e.Name, visited, depth)
	case *ast.CompositeLit:
		if isGinH(e) {
			return mapLiteralSchema(idx, e, nil, nil)
		}
		if index, ok := e.Type.(*ast.IndexExpr); ok {
			return schemaFromExpr(idx, index, visited, depth)
		}
		if index, ok := e.Type.(*ast.IndexListExpr); ok {
			if id, ok := index.X.(*ast.Ident); ok {
				return schemaFromTypeName(idx, id.Name+"["+typeString(index.Indices[0])+"]", visited, depth)
			}
		}
		return schemaFromTypeName(idx, typeString(e.Type), visited, depth)
	case *ast.IndexExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			return schemaFromTypeName(idx, id.Name+"["+typeString(e.Index)+"]", visited, depth)
		}
	case *ast.CallExpr:
		return schemaFromExpr(idx, e.Fun, visited, depth)
	}
	return nil
}

func mapLiteralSchema(idx *fileIndex, cl *ast.CompositeLit, fn *ast.FuncDecl, values handlerValues) *ir.Schema {
	sch := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
	for _, elt := range cl.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key := stringLit(kv.Key)
		sch.Properties[key] = literalSchema(idx, fn, kv.Value, values)
	}
	return sch
}

func literalSchema(idx *fileIndex, fn *ast.FuncDecl, e ast.Expr, values handlerValues) *ir.Schema {
	if call, ok := e.(*ast.CallExpr); ok {
		if s := values.call(call); s != nil {
			return s
		}
	}
	if lit, ok := e.(*ast.BasicLit); ok {
		switch lit.Kind {
		case token.STRING:
			return &ir.Schema{Type: "string"}
		case token.INT:
			return &ir.Schema{Type: "integer"}
		case token.FLOAT:
			return &ir.Schema{Type: "number"}
		}
	}
	if id, ok := e.(*ast.Ident); ok {
		if s := values[id.Name].schema; s != nil {
			return s
		}
		switch id.Name {
		case "true", "false":
			return &ir.Schema{Type: "boolean"}
		default:
			if fn != nil {
				if tn := inferVarType(fn, id.Name); tn != "" {
					if sch := schemaFromTypeName(idx, tn, map[string]bool{}, 0); sch != nil {
						return sch
					}
				}
			}
		}
	}
	if cl, ok := e.(*ast.CompositeLit); ok {
		if isGinH(cl) {
			return mapLiteralSchema(idx, cl, fn, values)
		}
		if tn := typeString(cl.Type); tn != "" {
			if sch := schemaFromTypeName(idx, tn, map[string]bool{}, 0); sch != nil {
				return sch
			}
		}
		if sch := schemaFromExpr(idx, e, map[string]bool{}, 0); sch != nil {
			return sch
		}
	}
	if sch := schemaFromExpr(idx, e, map[string]bool{}, 0); sch != nil && (sch.Type != "object" || len(sch.Properties) > 0) {
		return sch
	}
	return primitiveSchema(typeString(e))
}

func ginPathToOpenAPI(p string) string {
	var b strings.Builder
	i := 0
	for i < len(p) {
		if p[i] == ':' {
			j := i + 1
			for j < len(p) && p[j] != '/' {
				j++
			}
			b.WriteByte('{')
			b.WriteString(p[i+1 : j])
			b.WriteByte('}')
			i = j
			continue
		}
		if p[i] == '*' && i+1 < len(p) {
			j := i + 1
			for j < len(p) && p[j] != '/' {
				j++
			}
			b.WriteByte('{')
			b.WriteString(p[i+1 : j])
			b.WriteByte('}')
			i = j
			continue
		}
		b.WriteByte(p[i])
		i++
	}
	return b.String()
}

func stringLit(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.BasicLit:
		s, _ := strconv.Unquote(v.Value)
		return s
	}
	return ""
}

func handlerName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return exprName(v.X) + "." + v.Sel.Name
	case *ast.FuncLit:
		return ""
	}
	return ""
}

func exprName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return exprName(v.X) + "." + v.Sel.Name
	default:
		return ""
	}
}

func typeString(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.StarExpr:
		return "*" + typeString(v.X)
	case *ast.ArrayType:
		return "[]" + typeString(v.Elt)
	case *ast.MapType:
		// JSON encodes all map keys as strings. Keep the value expression
		// intact even when it is an array, a nested map or a generic.
		return "map[string]" + typeString(v.Value)
	case *ast.SelectorExpr:
		return typeString(v.X) + "." + v.Sel.Name
	case *ast.IndexExpr:
		return typeString(v.X) + "[" + typeString(v.Index) + "]"
	case *ast.IndexListExpr:
		var args []string
		for _, a := range v.Indices {
			args = append(args, typeString(a))
		}
		return typeString(v.X) + "[" + strings.Join(args, ",") + "]"
	default:
		return ""
	}
}

func recvTypeName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.StarExpr:
		if id, ok := v.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.Ident:
		return v.Name
	}
	return ""
}

func bindTargetType(e ast.Expr) string {
	u, ok := e.(*ast.UnaryExpr)
	if !ok || u.Op != token.AND {
		return ""
	}
	return typeString(u.X)
}

func bindIdent(e ast.Expr) string {
	u, ok := e.(*ast.UnaryExpr)
	if !ok || u.Op != token.AND {
		return ""
	}
	if id, ok := u.X.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func inferVarType(fn *ast.FuncDecl, name string) string {
	if fn == nil || fn.Body == nil || name == "" {
		return ""
	}
	var found string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if found != "" {
			return false
		}
		switch st := n.(type) {
		case *ast.ValueSpec:
			for _, id := range st.Names {
				if id.Name == name {
					found = typeString(st.Type)
					return false
				}
			}
		case *ast.AssignStmt:
			for i, lhs := range st.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok || id.Name != name || i >= len(st.Rhs) {
					continue
				}
				switch rhs := st.Rhs[i].(type) {
				case *ast.CompositeLit:
					found = typeString(rhs.Type)
					return false
				case *ast.UnaryExpr:
					if rhs.Op == token.AND {
						if cl, ok := rhs.X.(*ast.CompositeLit); ok {
							found = "*" + strings.TrimPrefix(typeString(cl.Type), "*")
							return false
						}
					}
				}
			}
		}
		return true
	})
	return found
}

func statusCode(e ast.Expr) string {
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.INT {
		return httpstatus.Resolve(lit.Value)
	}
	if sel, ok := e.(*ast.SelectorExpr); ok {
		return httpstatus.GoConstant(sel.Sel.Name)
	}
	return ""
}

func parseStructTag(tag, field string) (jsonName string, omit bool, required bool) {
	jsonName = field
	st := reflect.StructTag(tag)
	if v := st.Get("form"); v != "" {
		parts := strings.Split(v, ",")
		jsonName = parts[0]
		omit = len(parts) > 1 && parts[1] == "omitempty"
	} else if v := st.Get("json"); v != "" {
		parts := strings.Split(v, ",")
		jsonName = parts[0]
		omit = len(parts) > 1 && parts[1] == "omitempty"
	}
	for _, key := range []string{"binding", "validate"} {
		if tagRequired(st.Get(key)) {
			required = true
		}
	}
	return jsonName, omit, required
}

func tagRequired(v string) bool {
	for _, p := range strings.Split(v, ",") {
		if strings.TrimSpace(p) == "required" {
			return true
		}
	}
	return false
}

func importMap(f *ast.File) map[string]string {
	m := map[string]string{}
	for _, imp := range f.Imports {
		p := strings.Trim(imp.Path.Value, `"`)
		if imp.Name != nil {
			m[imp.Name.Name] = p
		} else {
			base := p[strings.LastIndex(p, "/")+1:]
			m[base] = p
		}
	}
	return m
}

func primitiveSchema(t string) *ir.Schema {
	t = strings.TrimPrefix(strings.TrimPrefix(t, "*"), "[]")
	switch strings.ToLower(t) {
	case "string":
		return &ir.Schema{Type: "string"}
	case "int", "int8", "int16", "int32", "int64", "uint", "uint32", "uint64":
		return &ir.Schema{Type: "integer"}
	case "float32", "float64":
		return &ir.Schema{Type: "number"}
	case "bool":
		return &ir.Schema{Type: "boolean"}
	default:
		return &ir.Schema{Type: "object"}
	}
}

func routeAffected(idx *fileIndex, r rawRoute, dset map[string]bool) bool {
	forward := buildGinTypeRefs(idx)
	seeds := map[string]bool{}
	for name, ti := range allTypes(idx) {
		if dset[pathnorm.FileKey(ti.file)] {
			seeds[name] = true
		}
	}
	aff := affected.Propagate(seeds, affected.Reverse(forward))
	checkBody := func(body *ast.BlockStmt, fileKey string) bool {
		if body == nil {
			return false
		}
		if fileKey != "" && dset[fileKey] {
			return true
		}
		wrap := &ast.FuncDecl{Type: &ast.FuncType{}, Body: body}
		for _, t := range typesInFunc(idx, wrap) {
			if aff[peelGoTypeRef(t)] {
				return true
			}
		}
		return false
	}
	if fn := findHandler(idx, r.handler); fn != nil {
		pos := idx.fset.Position(fn.Pos())
		if checkBody(fn.Body, pathnorm.FileKey(pos.Filename)) {
			return true
		}
	}
	if r.fnLit != nil {
		if checkBody(r.fnLit.Body, pathnorm.FileKey(r.file)) {
			return true
		}
	}
	return false
}

func allTypes(idx *fileIndex) map[string]*typeInfo {
	out := map[string]*typeInfo{}
	for _, pi := range idx.packages {
		for n, ti := range pi.types {
			out[n] = ti
		}
	}
	return out
}

func buildGinTypeRefs(idx *fileIndex) map[string][]string {
	refs := map[string][]string{}
	add := func(from, to string) {
		to = peelGoTypeRef(to)
		if from == "" || to == "" || from == to {
			return
		}
		refs[from] = append(refs[from], to)
	}
	for _, pi := range idx.packages {
		for name, ti := range pi.types {
			for _, f := range ti.fields {
				add(name, f.typ)
			}
		}
	}
	return refs
}

func peelGoTypeRef(t string) string {
	t = strings.TrimSpace(t)
	for {
		changed := false
		t = strings.TrimPrefix(t, "[]")
		t = strings.TrimPrefix(t, "*")
		if i := strings.LastIndex(t, "."); i >= 0 {
			t = t[i+1:]
			changed = true
		}
		if i := strings.Index(t, "["); i > 0 && strings.HasSuffix(t, "]") {
			if args := splitGenericArgs(t[i+1 : len(t)-1]); len(args) > 0 {
				t = args[0]
				changed = true
				continue
			}
			t = t[:i]
			changed = true
		}
		if !changed {
			break
		}
	}
	return t
}

func typesInFunc(idx *fileIndex, fn *ast.FuncDecl) []string {
	var out []string
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if _, ok := allTypes(idx)[id.Name]; ok {
			out = append(out, id.Name)
		}
		return true
	})
	return out
}

func sortParams(ep *ir.Endpoint) {
	sort.SliceStable(ep.Parameters, func(i, j int) bool {
		if ep.Parameters[i].In != ep.Parameters[j].In {
			return ep.Parameters[i].In < ep.Parameters[j].In
		}
		return ep.Parameters[i].Name < ep.Parameters[j].Name
	})
	ep.Parameters = slices.CompactFunc(ep.Parameters, func(a, b ir.Parameter) bool { return a.Key() == b.Key() })
}
