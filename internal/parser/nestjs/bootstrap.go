package nestjs

import (
	"path/filepath"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

// Bootstrap calls affect the whole application. Use the nearest enclosing
// application directory so sibling packages keep independent route prefixes.
type appRoutes struct {
	file            string
	prefix          string
	uri             bool
	versionPrefix   string
	defaultVersions []string
	exclude         []excludedRoute
}

type excludedRoute struct{ method, path string }

// Only accept complete static arguments. A string concatenation or an
// interpolated template is not a known prefix.
func staticArgument(p reader) (string, bool) {
	raw := p.next()
	if !quoted(raw) || (raw[0] == '`' && strings.Contains(raw, "${")) {
		return "", false
	}
	switch p.peek() {
	case "", ",", ";":
		return unquote(raw), true
	case "+", ".":
		return "", false
	}
	// Only a statement using automatic semicolon insertion can end here.
	return unquote(raw), p.line() > p.tokens[p.i-1].line
}

// An empty string is an explicit VERSION_NEUTRAL entry. A nil slice lets
// the route inherit its controller or application default.
func versionList(p reader) []string {
	if p.peek() == "[" {
		p = p.group()
	}
	var result []string
	for p.peek() != "" {
		if p.take("VERSION_NEUTRAL") {
			result = append(result, "")
		} else if version, ok := staticArgument(p); ok {
			result = append(result, version)
			p.next()
		} else {
			break
		}
		if !p.take(",") {
			break
		}
	}
	return result
}

func (idx *typeIndex) readAppRoutes(file string, p reader) {
	app := &appRoutes{file: file, versionPrefix: "v"}
	receivers := map[string]bool{}
	constants := map[string]reader{}
	// An application is normally assigned from NestFactory.create. Also
	// accept a standalone "app" snippet in conventional entry points.
	for i, tok := range p.tokens {
		if tok.text != "const" && tok.text != "let" && tok.text != "var" {
			continue
		}
		v := reader{tokens: p.tokens, i: i + 1}
		name := v.next()
		if !identifier(name) {
			continue
		}
		if v.take(":") {
			v.readType(0)
		}
		if !v.take("=") {
			continue
		}
		if tok.text == "const" {
			constants[name] = v
		}
		v.take("await")
		if v.take("NestFactory") && v.take(".") && v.take("create") {
			receivers[name] = true
		}
	}
	if len(receivers) == 0 {
		switch strings.ToLower(filepath.Base(file)) {
		case "main.ts", "bootstrap.ts", "app.ts":
			receivers["app"] = true
		default:
			return
		}
	}
	resolve := func(arg reader) reader {
		if value, ok := constants[arg.peek()]; ok {
			test := arg
			test.next()
			if test.peek() == "" || test.peek() == "," {
				return value
			}
		}
		return arg
	}
	configured := false
	for i, tok := range p.tokens {
		if !receivers[tok.text] || (i > 0 && p.tokens[i-1].text == ".") {
			continue
		}
		call := reader{tokens: p.tokens, i: i + 1}
		if !call.take(".") {
			continue
		}
		method := call.next()
		if call.peek() != "(" || call.tokens[call.i].close <= call.i {
			continue
		}
		args := call.group()
		switch method {
		case "setGlobalPrefix":
			prefix, ok := staticArgument(resolve(args))
			if !ok {
				continue
			}
			app.prefix = prefix
			app.exclude = nil
			args.next()
			if args.take(",") {
				app.exclude = readExclusions(resolve(args).option("exclude"))
			}
			configured = true
		case "enableVersioning":
			options := resolve(args)
			kind := resolve(options.option("type"))
			app.uri = options.peek() == "" || (kind.take("VersioningType") && kind.take(".") && kind.take("URI"))
			if !app.uri {
				continue
			}
			prefix := resolve(options.option("prefix"))
			if prefix.peek() == "false" {
				app.versionPrefix = ""
			} else if value, ok := staticArgument(prefix); ok {
				app.versionPrefix = value
			}
			app.defaultVersions = versionList(resolve(options.option("defaultVersion")))
			configured = true
		}
	}
	if !configured && !strings.EqualFold(filepath.Base(file), "main.ts") {
		return
	}
	if !configured {
		app.file = ""
	}
	if idx.apps == nil {
		idx.apps = map[string]*appRoutes{}
	}
	dir := filepath.Dir(file)
	if prev := idx.apps[dir]; prev == nil || prev.file == "" || configured && strings.EqualFold(filepath.Base(file), "main.ts") {
		idx.apps[dir] = app
	}
}

func readExclusions(p reader) []excludedRoute {
	if p.peek() != "[" {
		return nil
	}
	p = p.group()
	var excluded []excludedRoute
	for p.peek() != "" {
		path, method := p, "ALL"
		if p.peek() == "{" {
			path = p.option("path")
			m := p.option("method")
			if m.take("RequestMethod") && m.take(".") {
				method = m.next()
			} else if m.peek() != "" {
				method = ""
			}
		}
		if raw, ok := staticArgument(path); ok && method != "" {
			paths, _ := pathnorm.JSTemplates(ir.NormalizeHTTPPath(raw))
			for _, path := range paths {
				excluded = append(excluded, excludedRoute{method, path})
			}
		}
		p.group()
		if !p.take(",") {
			break
		}
	}
	return excluded
}

func (idx *typeIndex) appFor(file string) *appRoutes {
	for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
		if app := idx.apps[dir]; app != nil {
			return app
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}

func (idx *typeIndex) applyAppRoutes(routes []methodRoute) []methodRoute {
	routes = idx.applyModuleRoutes(routes)
	if len(idx.apps) == 0 {
		return routes
	}
	out := make([]methodRoute, 0, len(routes))
	for _, r := range routes {
		app := idx.appFor(r.file)
		if app == nil {
			out = append(out, r)
			continue
		}
		prefix := app.prefix
		if len(app.exclude) > 0 {
			paths, _ := pathnorm.JSTemplates(r.path)
			for _, ex := range app.exclude {
				if (ex.method == "ALL" || ex.method == r.method) && paths[0] == ex.path {
					prefix = ""
					break
				}
			}
		}
		r.configChanged = r.configChanged || idx.dirty[app.file]
		versions := r.versions
		if len(versions) == 0 {
			versions = app.defaultVersions
		}
		if !app.uri || len(versions) == 0 {
			r.path = ir.JoinPaths(prefix, r.path)
			out = append(out, r)
			continue
		}
		for _, v := range versions {
			route := r
			if v != "" {
				v = app.versionPrefix + v
			}
			route.path = ir.JoinPaths(prefix, ir.JoinPaths(v, r.path))
			out = append(out, route)
		}
	}
	return out
}
