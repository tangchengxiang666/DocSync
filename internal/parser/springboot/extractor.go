package springboot

import (
	"maps"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

var skipParamTypes = map[string]bool{
	"HttpServletRequest": true, "HttpServletResponse": true,
	"Principal":     true,
	"BindingResult": true, "Model": true, "ModelMap": true,
}

func extractContract(types []*TypeDecl, resolver *Resolver, file string) []ir.Endpoint {
	var endpoints []ir.Endpoint
	for _, td := range types {
		if td.Kind == "annotation" {
			continue
		}
		mode, ok := detectControllerMode(td, resolver)
		if !ok {
			continue
		}
		basePaths := resolveMappingPaths(classMappings(td, resolver), td, resolver)
		if len(basePaths) == 0 {
			basePaths = []string{""}
		}
		imports := td.Imports
		star := td.StarImports
		for _, m := range td.Methods {
			if mode == ctrlMVC && !methodHasResponseBody(m) {
				continue
			}
			for _, path := range basePaths {
				eps := extractMethod(td, m, path, resolver, file, imports, star)
				endpoints = append(endpoints, eps...)
			}
		}
	}
	return endpoints
}

type ctrlKind int

const (
	ctrlRest ctrlKind = iota
	ctrlMVC
)

func detectControllerMode(td *TypeDecl, resolver *Resolver) (ctrlKind, bool) {
	anns := expandAnnotations(td.Anns, td, resolver, 0)
	for _, ann := range anns {
		if ann.Name == "RestController" {
			return ctrlRest, true
		}
	}
	for _, ann := range anns {
		if ann.Name == "Controller" {
			for _, a := range anns {
				if a.Name == "ResponseBody" {
					return ctrlRest, true
				}
			}
			return ctrlMVC, true
		}
	}
	return ctrlRest, false
}

func methodHasResponseBody(m MethodDecl) bool {
	for _, ann := range m.Anns {
		if ann.Name == "ResponseBody" {
			return true
		}
	}
	return false
}

func classMappings(td *TypeDecl, resolver *Resolver) []Annotation {
	var out []Annotation
	for _, ann := range expandAnnotations(td.Anns, td, resolver, 0) {
		if isMappingAnn(ann.Name) {
			out = append(out, ann)
		}
	}
	return out
}

// expandAnnotations resolves Spring meta-annotations (custom composed annotations like @AdminApiController)
// up to depth 4, propagating path/value arguments when the custom annotation overrides them.
func expandAnnotations(anns []Annotation, ctx *TypeDecl, resolver *Resolver, depth int) []Annotation {
	if len(anns) == 0 || resolver == nil || depth >= 4 {
		return anns
	}
	var out []Annotation
	for _, ann := range anns {
		out = append(out, ann)
		if isMappingAnn(ann.Name) || ann.Name == "RestController" || ann.Name == "Controller" || ann.Name == "ResponseBody" {
			continue
		}
		var ctxPkg string
		var imports map[string]string
		var star []string
		if ctx != nil {
			ctxPkg = ctx.Package
			imports = ctx.Imports
			star = ctx.StarImports
		}
		ti := resolver.ResolveSimple(ann.Name, ctxPkg, imports, star)
		if ti == nil || ti.Decl == nil || ti.Decl.Kind != "annotation" {
			continue
		}
		metaAnns := expandAnnotations(ti.Decl.Anns, ti.Decl, resolver, depth+1)
		// If usage provides path/value (e.g. @AdminGet("/list")), override or join with meta mapping path
		usagePath := ""
		if v := ann.Args[""]; v != "" {
			usagePath = v
		} else if v := ann.Args["value"]; v != "" {
			usagePath = v
		} else if v := ann.Args["path"]; v != "" {
			usagePath = v
		}
		for _, ma := range metaAnns {
			if isMappingAnn(ma.Name) && usagePath != "" {
				cp := Annotation{Name: ma.Name, Line: ann.Line, Args: map[string]string{}}
				for k, v := range ma.Args {
					cp.Args[k] = v
				}
				metaPaths := annPaths(ma)
				if len(metaPaths) == 1 && metaPaths[0] != "" && !strings.HasPrefix(strings.TrimSpace(usagePath), "{") {
					joined := ir.JoinPaths(metaPaths[0], trimQuotes(usagePath))
					cp.Args[""] = `"` + joined + `"`
					delete(cp.Args, "value")
					delete(cp.Args, "path")
				} else {
					cp.Args[""] = usagePath
					delete(cp.Args, "value")
					delete(cp.Args, "path")
				}
				out = append(out, cp)
			} else {
				out = append(out, ma)
			}
		}
	}
	return out
}

func isMappingAnn(name string) bool {
	switch name {
	case "RequestMapping", "GetMapping", "PostMapping", "PutMapping", "DeleteMapping", "PatchMapping":
		return true
	}
	return false
}

func resolveMappingPaths(anns []Annotation, td *TypeDecl, resolver *Resolver) []string {
	rawPaths := mappingPaths(anns)
	if len(rawPaths) == 0 || resolver == nil {
		return rawPaths
	}
	out := make([]string, 0, len(rawPaths))
	for _, p := range rawPaths {
		if resolved, ok := resolver.ResolveConstExpr(p, td, 0); ok {
			out = append(out, resolved)
		} else {
			out = append(out, p)
		}
	}
	return out
}

func mappingPaths(anns []Annotation) []string {
	if len(anns) == 0 {
		return nil
	}
	var paths []string
	for _, ann := range anns {
		paths = append(paths, annPaths(ann)...)
	}
	return paths
}

func annPaths(ann Annotation) []string {
	if v, ok := ann.Args[""]; ok && v != "" {
		return splitPathArray(v)
	}
	for _, k := range []string{"value", "path"} {
		if v, ok := ann.Args[k]; ok {
			return splitPathArray(v)
		}
	}
	return []string{""}
}

func splitPathArray(v string) []string {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "{") {
		inner := strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(v, "}"), "{"))
		var out []string
		depth := 0
		var cur strings.Builder
		for _, r := range inner {
			switch r {
			case '{':
				depth++
				cur.WriteRune(r)
			case '}':
				depth--
				cur.WriteRune(r)
			case ',':
				if depth == 0 {
					p := trimQuotes(strings.TrimSpace(cur.String()))
					if p != "" {
						out = append(out, p)
					}
					cur.Reset()
				} else {
					cur.WriteRune(r)
				}
			default:
				cur.WriteRune(r)
			}
		}
		if s := trimQuotes(strings.TrimSpace(cur.String())); s != "" {
			out = append(out, s)
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{trimQuotes(v)}
}

func extractMethod(td *TypeDecl, m MethodDecl, base string, resolver *Resolver, file string, imports map[string]string, star []string) []ir.Endpoint {
	var methods []string
	var subPaths []string
	var consumes string
	for _, ann := range expandAnnotations(m.Anns, td, resolver, 0) {
		if !isMappingAnn(ann.Name) {
			continue
		}
		methods = append(methods, mappingHTTPMethods(ann.Name, ann.Args)...)
		if v := ann.Args["consumes"]; v != "" {
			consumes = v
		}
		subPaths = append(subPaths, resolveMappingPaths([]Annotation{ann}, td, resolver)...)
	}
	if len(methods) == 0 {
		return nil
	}
	if len(subPaths) == 0 {
		subPaths = []string{""}
	}
	if consumes == "" {
		for _, ann := range classMappings(td, resolver) {
			if v := ann.Args["consumes"]; v != "" {
				consumes = v
				break
			}
		}
	}
	var eps []ir.Endpoint
	for _, method := range methods {
		for _, sp := range subPaths {
			path, patterns := normalizePathConstraints(ir.JoinPaths(base, sp))
			ep := ir.Endpoint{
				Method: method, Path: path,
				Summary:    methodSummary(m),
				Controller: td.Name, MethodName: m.Name,
				SourceFile: file, Line: m.Line,
			}
			var multipartProps map[string]*ir.Schema
			var modelFields map[string]*ir.Schema
			var optionalMatrix []string
			for _, p := range m.Params {
				if skipParam(p) {
					continue
				}
				if partName, partSch, ok := multipartParamSchema(p, td.Package, resolver, imports, star); ok {
					if multipartProps == nil {
						multipartProps = map[string]*ir.Schema{}
					}
					multipartProps[partName] = partSch
					continue
				}
				if par := paramToIR(p, td.Package, resolver, imports, star); par != nil {
					if par.Style == "matrix" {
						ep.Path = matrixPath(ep.Path, p, par.Name)
						if !par.Required {
							optionalMatrix = append(optionalMatrix, par.Name)
							par.Required = true
						}
					}
					ep.Parameters = append(ep.Parameters, *par)
					continue
				}
				if body, required := bodySchema(p, td.Package, resolver, imports, star); body != nil {
					ep.RequestBody, ep.RequestBodyRequired = body, &required
					continue
				}
				if bindsModel(p) {
					schema := resolver.JavaTypeToSchema(p.Type, td.Package, imports, star, nil, 0)
					if schema != nil && len(schema.Properties) > 0 {
						if modelFields == nil {
							modelFields = map[string]*ir.Schema{}
						}
						maps.Copy(modelFields, schema.Properties)
					}
				}
			}
			if strings.Contains(ep.Path, "{*") {
				ep.Path = catchAllVariable.ReplaceAllString(ep.Path, "{$1}")
			}
			if len(patterns) > 0 || path != ep.Path {
				pathnorm.BindPathParams(&ep, patterns)
			}
			bindFormOrQuery(&ep, modelFields, multipartProps, consumes)
			var response *ir.Schema
			if !isVoid(m.ReturnType) {
				response = resolver.JavaTypeToSchema(m.ReturnType, td.Package, imports, star, nil, 0)
			}
			if len(m.ResponseCodes) > 0 {
				for _, code := range m.ResponseCodes {
					httpstatus.Set(&ep, code, response)
				}
			} else {
				httpstatus.Set(&ep, responseStatus(m.Anns, td.Anns), response)
			}
			eps = append(eps, matrixVariants(ep, optionalMatrix)...)
		}
	}
	return eps
}

func responseStatus(groups ...[]Annotation) string {
	for _, anns := range groups {
		for _, a := range anns {
			if a.Name == "ResponseStatus" {
				for _, k := range []string{"code", "value", ""} {
					if status := httpstatus.Resolve(a.Args[k]); status != "" {
						return status
					}
				}
			}
		}
	}
	return ""
}

// Matrix values are appended to a segment. OpenAPI style=matrix supplies
// the semicolon and key; the template itself needs only the placeholder.
func matrixPath(path string, p ParamDecl, name string) string {
	placeholder := "{" + name + "}"
	if strings.Contains(path, placeholder) {
		return path
	}
	for _, a := range p.Anns {
		if a.Name != "MatrixVariable" {
			continue
		}
		if v := trimQuotes(a.Args["pathVar"]); v != "" {
			anchor := "{" + v + "}"
			if before, after, ok := strings.Cut(path, anchor); ok {
				end := strings.IndexByte(after, '/')
				if end < 0 {
					end = len(after)
				}
				return before + anchor + after[:end] + placeholder + after[end:]
			}
		}
	}
	return path + placeholder
}

func mappingHTTPMethods(annName string, args map[string]string) []string {
	switch annName {
	case "GetMapping":
		return []string{"GET"}
	case "PostMapping":
		return []string{"POST"}
	case "PutMapping":
		return []string{"PUT"}
	case "DeleteMapping":
		return []string{"DELETE"}
	case "PatchMapping":
		return []string{"PATCH"}
	case "RequestMapping":
		if m, ok := args["method"]; ok {
			return expandHTTPMethods(m)
		}
		return []string{"GET"}
	}
	return nil
}

func expandHTTPMethods(raw string) []string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		var out []string
		for _, part := range splitPathArray(raw) {
			part = strings.ToUpper(part)
			if i := strings.LastIndex(part, "."); i >= 0 {
				part = part[i+1:]
			}
			if part != "" {
				out = append(out, part)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	m := strings.ToUpper(raw)
	if i := strings.LastIndex(m, "."); i >= 0 {
		m = m[i+1:]
	}
	if m == "" {
		return []string{"GET"}
	}
	return []string{m}
}

func skipParam(p ParamDecl) bool {
	return skipParamTypes[simpleTypeName(p.Type.Name)]
}

func paramToIR(p ParamDecl, pkg string, resolver *Resolver, imports map[string]string, star []string) *ir.Parameter {
	var in, style string
	var name string
	required := true
	for _, ann := range p.Anns {
		switch ann.Name {
		case "PathVariable", "MatrixVariable":
			if ann.Name == "MatrixVariable" {
				style = "matrix"
				required = !annHas(ann, "defaultValue") && !strings.EqualFold(trimQuotes(ann.Args["required"]), "false")
			}
			in = "path"
			name = annParamName(ann, p.Name)
		case "RequestParam", "RequestHeader", "CookieValue":
			switch ann.Name {
			case "RequestParam":
				in = "query"
			case "RequestHeader":
				in = "header"
			case "CookieValue":
				in = "cookie"
			}
			name = annParamName(ann, p.Name)
			required = !annHas(ann, "defaultValue") && !strings.EqualFold(trimQuotes(ann.Args["required"]), "false")
		case "RequestBody":
			return nil
		}
	}
	optional := unwrapOptional(&p)
	if in == "" {
		if !bindsModel(p) {
			return nil
		}
		for _, a := range p.Anns {
			if a.Name == "ModelAttribute" {
				return nil
			}
		}
		// Default RequestParam resolution accepts simple properties and their
		// arrays. A List<T> without @RequestParam uses a different resolver.
		jt := p.Type
		if simpleTypeName(jt.Name) == "Array" && len(jt.Args) == 1 {
			jt = jt.Args[0]
		}
		switch mapPrimitive(jt.Name) {
		case "boolean", "number", "string", "integer":
		default:
			ti := resolver.ResolveSimple(jt.Name, pkg, imports, star)
			if ti == nil || ti.Decl.Kind != "enum" {
				return nil
			}
		}
		name, in = p.Name, "query"
		required = false
	}
	if optional {
		required = in == "path" && style != "matrix"
	}
	sch := resolver.JavaTypeToSchema(p.Type, pkg, imports, star, nil, 0)
	desc := paramDescription(p.Anns)
	return &ir.Parameter{Name: name, In: in, Style: style, Required: required, Schema: sch, Description: desc}
}

func annParamName(ann Annotation, fallback string) string {
	for _, k := range []string{"value", "name"} {
		if v, ok := ann.Args[k]; ok && trimQuotes(v) != "" {
			return trimQuotes(v)
		}
	}
	if ann.Args[""] != "" && !strings.Contains(ann.Args[""], "=") {
		return trimQuotes(ann.Args[""])
	}
	return fallback
}

func annHas(ann Annotation, key string) bool {
	_, ok := ann.Args[key]
	return ok
}

func bodySchema(p ParamDecl, pkg string, resolver *Resolver, imports map[string]string, star []string) (*ir.Schema, bool) {
	for _, ann := range p.Anns {
		if ann.Name == "RequestBody" {
			required := !strings.EqualFold(trimQuotes(ann.Args["required"]), "false")
			return resolver.JavaTypeToSchema(p.Type, pkg, imports, star, nil, 0), required
		}
	}
	return nil, false
}

func multipartParamSchema(p ParamDecl, pkg string, resolver *Resolver, imports map[string]string, star []string) (string, *ir.Schema, bool) {
	optional := unwrapOptional(&p)
	isPartAnn := false
	partName := p.Name
	required := true
	for _, ann := range p.Anns {
		if ann.Name == "RequestPart" {
			isPartAnn = true
			partName = annParamName(ann, p.Name)
			if v, ok := ann.Args["required"]; ok {
				required = strings.EqualFold(trimQuotes(v), "true")
			}
		} else if ann.Name == "RequestParam" && isMultipartFileType(p.Type) {
			partName = annParamName(ann, p.Name)
			if v, ok := ann.Args["required"]; ok {
				required = strings.EqualFold(trimQuotes(v), "true")
			}
		}
	}
	isFile := isMultipartFileType(p.Type)
	if !isPartAnn && !isFile {
		return "", nil, false
	}
	var sch *ir.Schema
	if isFile {
		if p.Type.ArrayDims > 0 || isArrayType(p.Type.Name) {
			sch = &ir.Schema{Type: "array", Items: &ir.Schema{Type: "string", Format: "binary"}}
		} else {
			sch = &ir.Schema{Type: "string", Format: "binary"}
		}
	} else {
		sch = resolver.JavaTypeToSchema(p.Type, pkg, imports, star, nil, 0)
	}
	sch.Required = required && !optional
	if desc := paramDescription(p.Anns); desc != "" && sch.Description == "" {
		sch.Description = desc
	}
	return partName, sch, true
}

func isMultipartFileType(jt JavaType) bool {
	if simpleTypeName(jt.Name) == "MultipartFile" {
		return true
	}
	if isArrayType(jt.Name) && len(jt.Args) > 0 && simpleTypeName(jt.Args[0].Name) == "MultipartFile" {
		return true
	}
	return false
}

func isVoid(jt JavaType) bool {
	n := simpleTypeName(jt.Name)
	return n == "" || n == "void" || n == "Void" || n == "Unit"
}

func unwrapOptional(p *ParamDecl) bool {
	if simpleTypeName(p.Type.Name) != "Optional" || len(p.Type.Args) != 1 {
		return false
	}
	p.Type = p.Type.Args[0]
	return true
}

// OpenAPI path parameters are always required. Model omission with a
// separate template and never emit a dangling path parameter.
func matrixVariants(ep ir.Endpoint, names []string) []ir.Endpoint {
	variants := []ir.Endpoint{ep}
	for _, name := range names {
		if len(variants) >= 64 {
			variants[0].RouteApproximate = true
			break
		}
		for _, prev := range variants {
			next := prev
			next.Path = strings.Replace(prev.Path, "{"+name+"}", "", 1)
			next.Parameters = nil
			for _, p := range prev.Parameters {
				if p.Style != "matrix" || p.Name != name {
					next.Parameters = append(next.Parameters, p)
				}
			}
			variants = append(variants, next)
		}
	}
	return variants
}
