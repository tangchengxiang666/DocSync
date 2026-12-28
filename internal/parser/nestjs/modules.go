package nestjs

import "github.com/tangchengxiang666/DocSync/internal/ir"

type moduleRegistration struct {
	file  string
	table reader
}

type modulePath struct {
	path    string
	changed bool
}

func (f *tsFile) readArray(p reader) {
	name := p.next()
	if !identifier(name) {
		return
	}
	if p.take(":") {
		p.readType(0)
	}
	if p.take("=") && p.peek() == "[" {
		if f.arrays == nil {
			f.arrays = map[string]reader{}
		}
		f.arrays[name] = p
	}
}

func (idx *typeIndex) readRegistrations(file string, tokens []token) {
	for i, tok := range tokens {
		if tok.text != "register" || i < 2 || tokens[i-1].text != "." {
			continue
		}
		name := tokens[i-2].text
		if ref, ok := idx.files[file].imports[name]; ok {
			if ref.module != "@nestjs/core" || ref.name != "RouterModule" {
				continue
			}
		} else if name != "RouterModule" {
			continue
		}
		call := reader{tokens: tokens, i: i + 1}
		if call.peek() == "(" {
			idx.registrations = append(idx.registrations, moduleRegistration{file, call.group()})
		}
	}
}

// Accept a class or namespace member, never just the leading token of a call.
func moduleRef(p reader) string {
	if !identifier(p.peek()) {
		return ""
	}
	name := p.next()
	if p.take(".") && identifier(p.peek()) {
		name += "." + p.next()
	}
	if p.peek() != "" && p.peek() != "," {
		return ""
	}
	return name
}

func (res *resolver) resolveArray(file string, arg reader) (string, reader) {
	if arg.peek() != "[" {
		file, name := res.symbol(file, moduleRef(arg))
		if f := res.index.files[file]; f != nil {
			return file, f.arrays[name]
		}
		return "", reader{}
	}
	return file, arg
}

// A child entry may be a module class directly, or a path with more children.
// Scope dirty state to the branch that referenced the changed module.
func (res resolver) mountModules(file string, arg reader, prefix string, paths map[*tsType]modulePath, depth int, remaining *int) {
	if depth >= maxDepth || *remaining <= 0 {
		return
	}
	file, arg = res.resolveArray(file, arg)
	list := arg.group()
	for list.peek() != "" && *remaining > 0 {
		*remaining--
		entry := list
		list.group()
		for list.peek() != "" && !list.take(",") {
			list.group()
		}
		path, module := prefix, entry
		if entry.peek() == "{" {
			part, ok := staticArgument(entry.option("path"))
			if !ok {
				continue
			}
			path = ir.JoinPaths(prefix, part)
			module = entry.option("module")
		}
		if name := moduleRef(module); name != "" {
			branch := res
			if t := branch.lookup(file, name); t != nil {
				paths[t] = modulePath{path, branch.changed}
			}
		}
		if entry.peek() == "{" {
			if children := entry.option("children"); children.peek() != "" {
				res.mountModules(file, children, path, paths, depth+1, remaining)
			}
		}
	}
}

// Only controllers declared by the mounted module receive its path. Importing
// another module does not mount its controllers. Apply before URI versioning.
func (idx *typeIndex) applyModuleRoutes(routes []methodRoute) []methodRoute {
	if len(idx.registrations) == 0 {
		return routes
	}
	modules := map[*tsType]modulePath{}
	for _, reg := range idx.registrations {
		res := resolver{index: idx, changed: idx.dirty[reg.file]}
		remaining := maxSchemaNodes
		res.mountModules(reg.file, reg.table, "", modules, 0, &remaining)
	}
	// Nest keeps the last registration per module, but two different
	// modules can legitimately declare the same controller.
	controllers := map[*tsType]map[string]bool{}
	for module, path := range modules {
		res := resolver{index: idx, changed: path.changed}
		file, values := res.resolveArray(module.file, idx.controllers[module])
		list := values.group()
		for list.peek() != "" {
			branch := res
			if name := moduleRef(list); name != "" {
				if t := branch.lookup(file, name); t != nil {
					if controllers[t] == nil {
						controllers[t] = map[string]bool{}
					}
					controllers[t][path.path] = controllers[t][path.path] || branch.changed
				}
			}
			for list.peek() != "" && !list.take(",") {
				list.group()
			}
		}
	}
	out := make([]methodRoute, 0, len(routes))
	for _, route := range routes {
		paths := controllers[idx.files[route.file].types[route.controller]]
		if len(paths) == 0 {
			out = append(out, route)
			continue
		}
		for prefix, changed := range paths {
			mounted := route
			mounted.path = ir.JoinPaths(prefix, route.path)
			mounted.configChanged = changed
			out = append(out, mounted)
		}
	}
	return out
}
