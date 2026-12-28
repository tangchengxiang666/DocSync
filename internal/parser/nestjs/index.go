package nestjs

import (
	"path/filepath"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

type typeIndex struct {
	dirty         map[string]bool
	files         map[string]*tsFile
	apps          map[string]*appRoutes
	registrations []moduleRegistration
	controllers   map[*tsType]reader
	// Only fall back to unqualified lookups if the name is unambiguous.
	unique map[string]*tsType
}

type tsFile struct {
	types   map[string]*tsType
	imports map[string]importRef
	arrays  map[string]reader
}

type importRef struct{ module, name string }

func newIndex() *typeIndex {
	return &typeIndex{files: map[string]*tsFile{}, unique: map[string]*tsType{}}
}

func (idx *typeIndex) parseFile(src, file string) []methodRoute {
	f := &tsFile{types: map[string]*tsType{}, imports: map[string]importRef{}}
	idx.files[file] = f
	var routes []methodRoute
	p := lex(src)
	if strings.Contains(src, "setGlobalPrefix") || strings.Contains(src, "enableVersioning") || strings.Contains(src, "NestFactory") {
		idx.readAppRoutes(file, p)
	}
	for p.peek() != "" {
		ds := p.decorators()
		exported := p.take("export")
		if exported && (p.peek() == "{" || p.peek() == "type" && p.i+1 < len(p.tokens) && p.tokens[p.i+1].text == "{") {
			// Named barrel exports have the same binding direction as imports.
			f.readImport(&p)
			continue
		}
		isDefault := p.take("default")
		p.take("abstract")
		switch p.peek() {
		case "const":
			p.next()
			f.readArray(p)
		case "import":
			p.next()
			f.readImport(&p)
		case "type", "interface", "class", "enum":
			kind := p.next()
			if !identifier(p.peek()) {
				continue
			}
			t := &tsType{name: p.next(), file: file, params: p.typeParams(0), alias: kind == "type"}
			if kind == "enum" {
				if p.peek() != "{" {
					continue
				}
				body := p.group()
				t.body = body.enumMembers(t.name)
			} else if t.alias {
				if !p.take("=") {
					continue
				}
				t.body = p.readType(0)
			} else {
				var bases []*typeExpr
				if p.take("extends") {
					for {
						if b := p.baseType(0); b != nil {
							bases = append(bases, b)
						}
						if !p.take(",") {
							break
						}
					}
				}
				if p.take("implements") {
					for {
						p.readType(0)
						if !p.take(",") {
							break
						}
					}
				}
				if p.peek() != "{" {
					continue
				}
				body := p.group()
				if mod, ok := ds.find("Module"); ok {
					if idx.controllers == nil {
						idx.controllers = make(map[*tsType]reader)
					}
					idx.controllers[t] = mod.option("controllers")
				}
				args, _ := ds.find("Controller")
				prefixes := decoratorPaths(args)
				var versions []string
				if args.peek() == "{" {
					versions = versionList(args.option("version"))
				}
				t.body = body.members(0, func(handler string, md decorators, params reader, result *typeExpr) {
					r, paths := methodInfo(t.name, handler, file, md, params, result)
					r.versions = versions
					if v, ok := md.find("Version"); ok {
						r.versions = versionList(v)
					}
					for _, prefix := range prefixes {
						for _, path := range paths {
							r.path = ir.JoinPaths(prefix, path)
							routes = append(routes, r)
						}
					}
				})
				if len(bases) > 0 {
					t.body = expr("&", append(bases, t.body)...)
				}
			}
			if t.body == nil {
				continue
			}
			f.types[t.name] = t
			if isDefault {
				f.types["default"] = t
			}
			if _, exists := idx.unique[t.name]; exists {
				idx.unique[t.name] = nil
			} else {
				idx.unique[t.name] = t
			}
		default:
			p.group()
		}
	}
	if strings.Contains(src, "register") {
		idx.readRegistrations(file, p.tokens)
	}
	return routes
}

func (f *tsFile) readImport(p *reader) {
	p.take("type")
	names := map[string]string{}
	if identifier(p.peek()) {
		names[p.next()] = "default"
		p.take(",")
	}
	if p.take("*") {
		if p.take("as") {
			names[p.next()] = "*"
		}
	} else if p.peek() == "{" {
		list := p.group()
		for list.peek() != "" {
			list.take("type")
			name := list.next()
			local := name
			if list.take("as") {
				local = list.next()
			}
			names[local] = name
			if !list.take(",") {
				break
			}
		}
	}
	if !p.take("from") || !quoted(p.peek()) {
		return
	}
	module := unquote(p.next())
	for local, name := range names {
		f.imports[local] = importRef{module, name}
	}
}

func (res *resolver) lookup(file, name string) *tsType {
	file, name = res.symbol(file, name)
	if file == "" {
		return nil
	}
	if t := res.index.files[file].types[name]; t != nil {
		return t
	}
	return res.index.unique[name]
}

// Route tables and class references follow the same import and re-export chain.
func (res *resolver) symbol(file, name string) (string, string) {
	idx := res.index
	// Bound re-export chains, including cycles between index files.
	for depth := 0; depth < maxDepth; depth++ {
		f := idx.files[file]
		if f == nil {
			break
		}
		res.changed = res.changed || idx.dirty[file]
		local, member, _ := strings.Cut(name, ".")
		ref, ok := f.imports[local]
		if !ok {
			return file, name
		}
		name = ref.name
		if name == "*" {
			name = member
		}
		if !strings.HasPrefix(ref.module, ".") {
			if name == "default" {
				name = local
			}
			return file, name
		}
		path := filepath.Join(filepath.Dir(file), strings.TrimSuffix(ref.module, ".js"))
		file = ""
		for _, candidate := range []string{path + ".ts", filepath.Join(path, "index.ts"), path} {
			key := pathnorm.FileKey(candidate)
			if idx.files[key] != nil {
				file = key
				break
			}
		}
	}
	return "", ""
}
