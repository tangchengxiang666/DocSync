package nestjs

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

const maxDepth = 64

// Parser statically analyzes NestJS TypeScript controllers.
type Parser struct{}

func New() *Parser { return &Parser{} }

type methodRoute struct {
	controller, handler, method, path, file string
	patterns                                map[string]string
	line                                    int
	params                                  []binding
	result                                  *typeExpr
	statusCode, uploadField                 string
	multiple                                bool
	versions                                []string
	configChanged                           bool
}

type binding struct {
	kind, key    string
	typ          *typeExpr
	optional     bool
	defaultValue any
}

func (p *Parser) Parse(srcDir string) (*ir.Contract, error) { return scan(srcDir, nil) }

func (p *Parser) ParseChanged(srcDir string, changedFiles []string) (*ir.Contract, error) {
	dirty, err := pathnorm.DirtySet(srcDir, changedFiles, ".ts")
	if err != nil {
		return nil, err
	}
	if len(dirty) == 0 {
		return &ir.Contract{}, nil
	}
	return scan(srcDir, dirty)
}

func scan(srcDir string, dirty map[string]bool) (*ir.Contract, error) {
	root, err := pathnorm.AbsNorm(srcDir)
	if err != nil {
		return nil, err
	}
	index := newIndex()
	index.dirty = dirty
	var routes []methodRoute
	err = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "node_modules", "dist", "build":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".d.ts") || strings.HasSuffix(path, ".spec.ts") || strings.HasSuffix(path, ".test.ts") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		routes = append(routes, index.parseFile(string(data), pathnorm.FileKey(path))...)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &ir.Contract{Endpoints: buildEndpoints(index, routes)}, nil
}

func parseController(src, file string) []methodRoute { return newIndex().parseFile(src, file) }

func decoratorPaths(args reader) []string {
	if args.peek() == "{" {
		args = args.option("path")
	}
	if args.peek() == "[" {
		args = args.group()
	}
	var paths []string
	for quoted(args.peek()) {
		paths = append(paths, unquote(args.next()))
		if !args.take(",") {
			break
		}
	}
	if len(paths) == 0 {
		return []string{""}
	}
	return paths
}

func methodInfo(controller, handler, file string, ds decorators, params reader, result *typeExpr) (methodRoute, []string) {
	r := methodRoute{controller: controller, handler: handler, file: file, result: result}
	var paths []string
	for _, d := range ds {
		a := d.args
		switch d.name {
		case "Get", "Post", "Put", "Delete", "Patch", "Head", "Options":
			r.method = strings.ToUpper(d.name)
			r.line = d.line
			paths = decoratorPaths(a)
		case "HttpCode":
			v := a.next()
			for a.take(".") {
				v += "." + a.next()
			}
			r.statusCode = httpstatus.Resolve(v)
		case "UseInterceptors":
			for a.peek() != "" {
				kind := a.next()
				if (kind == "FileInterceptor" || kind == "FilesInterceptor") && a.peek() == "(" {
					field := a.group().peek()
					if quoted(field) {
						r.uploadField = unquote(field)
						r.multiple = kind == "FilesInterceptor"
					}
				}
			}
		case "ApiOkResponse", "ApiCreatedResponse", "ApiAcceptedResponse":
			t := a.option("type")
			list := a.option("isArray").peek() == "true"
			if t.peek() == "(" {
				t.group()
				t.take("=>")
			}
			if t.peek() == "[" {
				t = t.group()
				list = true
			}
			if sch := t.readType(0); sch != nil {
				if list {
					sch = expr("Array", sch)
				}
				r.result = sch
			}
		}
	}
	if r.method != "" {
		r.params = parseBindings(params)
	}
	return r, paths
}

var numericDefault = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

func parseBindings(p reader) []binding {
	var out []binding
	for p.peek() != "" {
		ds := p.decorators()
		p.modifiers()
		if p.peek() == "" {
			break
		}
		p.group() // parameter name or destructuring pattern
		optional := p.take("?")
		var t *typeExpr
		if p.take(":") {
			t = p.readType(0)
		}
		var initial any
		if p.take("=") {
			optional = true
			initial = scalarDefault(p)
			if t == nil {
				switch {
				case numericDefault.MatchString(p.peek()), p.peek() == "-":
					t = expr("number")
				case p.peek() == "true" || p.peek() == "false":
					t = expr("boolean")
				default:
					t = expr("string")
				}
			}
		}
		for _, d := range ds {
			switch d.name {
			case "Body", "Query", "Headers":
				key := ""
				if s := d.args.peek(); quoted(s) {
					key = unquote(s)
				}
				if t != nil || key != "" {
					b := binding{kind: d.name, key: key, typ: t, optional: optional}
					if b.kind == "Query" && key != "" {
						b.defaultValue = initial
						b.applyQueryPipes(d.args)
					}
					out = append(out, b)
				}
			}
		}
		for p.peek() != "" && !p.take(",") {
			p.group()
		}
	}
	return out
}

func buildEndpoints(idx *typeIndex, routes []methodRoute) []ir.Endpoint {
	if idx == nil {
		idx = newIndex()
	}
	var eps []ir.Endpoint
	seen := map[string]bool{}
	for _, r := range expandRouteTemplates(idx.applyAppRoutes(routes)) {
		key := r.method + " " + r.path
		if seen[key] {
			continue
		}
		seen[key] = true
		ep := ir.Endpoint{Method: r.method, Path: ir.NormalizeHTTPPath(r.path), Controller: r.controller, MethodName: r.handler, SourceFile: r.file, Line: r.line}
		res := resolver{index: idx, visiting: map[*typeExpr]bool{}, changed: idx.dirty == nil || idx.dirty[r.file] || r.configChanged}
		res.bind(r, &ep)
		var response *ir.Schema
		if r.result == nil {
			response = &ir.Schema{Type: "object"}
		} else {
			response = res.schema(r.file, r.result, nil, 0)
		}
		if !res.changed {
			continue
		}
		if r.method == "POST" && r.statusCode == "" {
			r.statusCode = "201"
		}
		httpstatus.Set(&ep, r.statusCode, response)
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

func (res *resolver) bind(r methodRoute, ep *ir.Endpoint) {
	pathnorm.BindPathParams(ep, r.patterns)
	fields := map[string]*ir.Schema{}
	named := map[string]bool{}
	for _, b := range r.params {
		if b.kind == "Query" && b.key != "" {
			named[b.key] = true
		}
	}
	for _, b := range r.params {
		sch := res.schema(r.file, b.typ, nil, 0)
		if sch == nil {
			continue
		}
		switch b.kind {
		case "Body":
			if b.key != "" {
				fields[b.key] = sch
				continue
			}
			ep.RequestBody = sch
			if b.optional || res.optional[sch] {
				required := false
				ep.RequestBodyRequired = &required
			}
		case "Query":
			if b.key != "" {
				required := !b.optional && !res.optional[sch]
				if b.defaultValue != nil {
					copy := *sch
					copy.Default = b.defaultValue
					sch = &copy
				}
				ep.Parameters = append(ep.Parameters, ir.Parameter{Name: b.key, In: "query", Required: required, Schema: sch})
			} else {
				for key, prop := range sch.Properties {
					if named[key] {
						delete(sch.Properties, key)
						continue
					}
					named[key] = true
					if b.optional {
						prop.Required = false
					}
				}
				ep.AppendQueryFields(sch.Properties)
			}
		case "Headers":
			if b.key != "" && !ir.IsReservedHeader(b.key) {
				ep.Parameters = append(ep.Parameters, ir.Parameter{Name: b.key, In: "header", Schema: sch})
			}
		}
	}
	if ep.RequestBody == nil && len(fields) > 0 {
		ep.RequestBody = &ir.Schema{Type: "object", Properties: fields}
	}
	if r.uploadField != "" {
		if ep.RequestBody != nil {
			for name, prop := range ep.RequestBody.Properties {
				fields[name] = prop
			}
		}
		file := &ir.Schema{Type: "string", Format: "binary"}
		if r.multiple {
			file = &ir.Schema{Type: "array", Items: file}
		}
		fields[r.uploadField] = file
		ep.RequestContentType = "multipart/form-data"
		ep.RequestBody = &ir.Schema{Type: "object", Properties: fields}
	}
}
