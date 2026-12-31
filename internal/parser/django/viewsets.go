package django

import (
	"cmp"
	"regexp"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/parser/mounts"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
	"github.com/tangchengxiang666/DocSync/internal/parser/pymounts"
)

type viewAction struct {
	method, suffix, action string
	custom                 *actionSource
}
type viewClass struct {
	bases      []string
	methods    map[string][]viewAction
	attributes map[string]string
}

type viewIndex struct {
	classes map[mounts.Node]viewClass
	byName  map[string][]mounts.Node
	imports map[string]pymounts.Imports
}

var (
	viewSetClass    = regexp.MustCompile(`(?m)^class[ \t]+(\w+)[ \t]*(?:\(([^)]*)\))?[ \t]*:`)
	viewAllowed     = regexp.MustCompile(`^http_method_names\s*(?::[^=]+)?=\s*(.*)$`)
	literalMethod   = regexp.MustCompile(`^(?:"[a-zA-Z]+"|'[a-zA-Z]+')$`)
	viewLookup      = regexp.MustCompile(`^(lookup_field|lookup_url_kwarg)\s*=\s*(?:['"](\w+)['"]|None\b)`)
	viewMethod      = regexp.MustCompile(`^(?:async\s+)?def\s+(\w+)\s*\(`)
	actionDecorator = regexp.MustCompile(`^@(?:\w+\.)*action\s*\(`)
	actionDetail    = regexp.MustCompile(`\bdetail\s*=\s*True\b`)
	actionMethods   = regexp.MustCompile(`\bmethods\s*=\s*[\[(]([^\])]+)[\])]`)
	actionPath      = regexp.MustCompile(`\burl_path\s*=\s*r?['"]([^'"]+)['"]`)
	standardActions = []viewAction{
		{"GET", "", "list", nil}, {"GET", "{pk}", "retrieve", nil},
		{"POST", "", "create", nil}, {"PUT", "{pk}", "update", nil},
		{"PATCH", "{pk}", "partial_update", nil}, {"DELETE", "{pk}", "destroy", nil},
	}
)

// Index all classes before resolving registrations. A mixin or an indirect
// base can have any name and can appear after the file containing the router.
func indexViews(files []string, sources map[string]string) viewIndex {
	idx := viewIndex{classes: map[mounts.Node]viewClass{}, byName: map[string][]mounts.Node{}, imports: map[string]pymounts.Imports{}}
	for _, file := range files {
		src := sources[file]
		idx.imports[file] = pymounts.ParseImports(src)
		for _, m := range viewSetClass.FindAllStringSubmatchIndex(src, -1) {
			name := src[m[2]:m[3]]
			n := mounts.Node{File: file, Name: name}
			cls := readViewClass(src[m[1]:])
			if m[4] >= 0 {
				for _, base := range strings.Split(src[m[4]:m[5]], ",") {
					if base = strings.TrimSpace(base); base != "" {
						cls.bases = append(cls.bases, base)
					}
				}
			}
			idx.classes[n] = cls
			idx.byName[name] = append(idx.byName[name], n)
		}
	}
	return idx
}

func readViewClass(body string) viewClass {
	cls := viewClass{methods: map[string][]viewAction{}, attributes: map[string]string{}}
	var pending string
	indent := 0

	for body != "" {
		var line string
		line, body, _ = strings.Cut(body, "\n")
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		depth := len(line) - len(strings.TrimLeft(line, " \t"))
		if depth == 0 {
			break
		}
		if indent == 0 {
			indent = depth
		}
		if depth != indent {
			continue
		}
		if m := viewAllowed.FindStringSubmatch(trim); m != nil {
			cls.attributes["http_method_names"], body = viewDeclaration(m[1], body, indent)
			continue
		}
		if actionDecorator.MatchString(trim) {
			pending, body = viewDeclaration(trim, body, indent)
			continue
		}
		if strings.HasPrefix(trim, "@") {
			continue
		}
		if d := viewMethod.FindStringSubmatch(trim); d != nil {
			// An undecorated override also hides an inherited @action.
			cls.methods[d[1]] = nil
			if pending != "" {
				var custom *actionSource
				custom, body = readAction(pending, trim, body, indent)
				cls.methods[d[1]] = extraActions(d[1], pending, custom)
			}
		}
		if ser := reSerClass.FindStringSubmatch(trim); ser != nil {
			cls.attributes["serializer_class"] = ser[1]
		}
		if lookup := viewLookup.FindStringSubmatch(trim); lookup != nil {
			cls.attributes[lookup[1]] = lookup[2]
		}
		pending = ""
	}
	return cls
}

// Join a multi-line decorator or method allowlist without reading into
// the next class. A dynamic expression is left for the caller to ignore.
func viewDeclaration(line, body string, indent int) (string, string) {
	line, _, _ = strings.Cut(line, "#")
	line = strings.TrimSpace(line)
	var end string
	switch {
	case strings.HasPrefix(line, "["):
		end = "]"
	case strings.HasPrefix(line, "("), strings.HasPrefix(line, "@"):
		end = ")"
	default:
		return line, body
	}
	for body != "" {
		if strings.HasPrefix(line, "(") {
			if pathnorm.ConstraintEnd(line[1:], '(', ')') >= 0 {
				break
			}
		} else if strings.HasSuffix(line, end) || (!strings.HasPrefix(line, "@") && strings.Contains(line, end)) {
			break
		}
		next, rest, _ := strings.Cut(body, "\n")
		if strings.TrimSpace(next) != "" && len(next)-len(strings.TrimLeft(next, " \t")) < indent {
			break
		}
		body = rest
		next, _, _ = strings.Cut(next, "#")
		line += " " + strings.TrimSpace(next)
	}
	return line, body
}

var mixinMethods = map[string][]string{
	"ModelViewSet":         {"list", "retrieve", "create", "update", "partial_update", "destroy"},
	"ReadOnlyModelViewSet": {"list", "retrieve"},
	"ListModelMixin":       {"list"},
	"RetrieveModelMixin":   {"retrieve"},
	"CreateModelMixin":     {"create"},
	"UpdateModelMixin":     {"update", "partial_update"},
	"DestroyModelMixin":    {"destroy"},
}

func (idx viewIndex) resolve(file, ref string) mounts.Node {
	n := idx.imports[file].Resolve(file, ref, idx.byName)
	if _, ok := idx.classes[n]; ok {
		return n
	}
	// Some source scans omit the import or start inside the package.
	name := ref[strings.LastIndexByte(ref, '.')+1:]
	if candidates := idx.byName[name]; len(candidates) == 1 {
		return candidates[0]
	}
	return mounts.Node{}
}

type viewSet struct {
	actions    []viewAction
	defaults   map[string]bool
	serializer string
	changed    bool
}

// GenericAPIView mixins provide actions, not HTTP handlers. Only the
// concrete generic classes below wire those actions into the dispatcher.
var genericHTTP = map[string][]string{
	"APIView": {}, "GenericAPIView": {},
	"CreateAPIView": {"post"}, "ListAPIView": {"get"}, "RetrieveAPIView": {"get"},
	"DestroyAPIView": {"delete"}, "UpdateAPIView": {"put", "patch"},
	"ListCreateAPIView":            {"get", "post"},
	"RetrieveUpdateAPIView":        {"get", "put", "patch"},
	"RetrieveDestroyAPIView":       {"get", "delete"},
	"RetrieveUpdateDestroyAPIView": {"get", "put", "patch", "delete"},
}

type resolvedView struct {
	methods                     map[string][]viewAction
	defaults                    map[string]bool // handlers supplied by DRF, not overridden by the application
	attrs                       map[string]string
	changed, api, list, partial bool
}

func (idx viewIndex) inherited(file, ref string, dirty map[string]bool) resolvedView {
	v := resolvedView{defaults: map[string]bool{}}
	seen := map[mounts.Node]bool{}
	methods := map[string][]viewAction{}
	attrs := map[string]string{}
	addGeneric := func(name string) bool {
		handlers, ok := genericHTTP[name]
		if !ok {
			return false
		}
		v.api = true
		v.list = v.list || name == "ListAPIView" || name == "ListCreateAPIView"
		for _, method := range handlers {
			if _, set := methods[method]; !set {
				methods[method] = nil
				v.defaults[method] = true
				if method == "patch" {
					v.partial = true
				}
			}
		}
		return true
	}
	var visit func(mounts.Node)
	visit = func(n mounts.Node) {
		if seen[n] || n.File == "" {
			return
		}
		seen[n] = true
		v.changed = v.changed || dirty[n.File]
		cls := idx.classes[n]
		for key, value := range cls.attributes {
			if _, set := attrs[key]; !set {
				attrs[key] = value
			}
		}
		for name, actions := range cls.methods {
			if _, set := methods[name]; !set {
				methods[name] = actions
			}
		}
		for _, base := range cls.bases {
			qualified := idx.imports[n.File].Expand(base)
			name := qualified[strings.LastIndexByte(qualified, '.')+1:]
			if addGeneric(name) {
				continue
			}
			if standard, ok := mixinMethods[name]; ok {
				for _, method := range standard {
					if _, set := methods[method]; !set {
						methods[method] = nil
						v.defaults[method] = true
					}
				}
			} else if name != "ViewSet" && name != "GenericViewSet" {
				visit(idx.resolve(n.File, base))
			}
		}
	}
	root := idx.resolve(file, ref)
	if root.File != "" {
		visit(root)
	} else {
		name := idx.imports[file].Expand(ref)
		addGeneric(name[strings.LastIndexByte(name, '.')+1:])
	}
	v.methods, v.attrs = methods, attrs
	return v
}

func (v resolvedView) handlers() []string {
	if !v.api {
		return nil
	}
	allowed := allowedMethods(v.attrs["http_method_names"])
	var out []string
	for _, name := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE"} {
		if _, ok := v.methods[strings.ToLower(name)]; ok && (allowed == nil || allowed[name]) {
			out = append(out, name)
		}
	}
	return out
}

func (idx viewIndex) routes(file, ref string, dirty map[string]bool) viewSet {
	v := idx.inherited(file, ref, dirty)
	methods, attrs := v.methods, v.attrs
	vs := viewSet{serializer: attrs["serializer_class"], changed: v.changed, defaults: v.defaults}
	lookup := cmp.Or(attrs["lookup_url_kwarg"], attrs["lookup_field"], "pk")
	for _, action := range standardActions {
		if _, ok := methods[action.action]; ok {
			vs.actions = append(vs.actions, action)
		}
	}
	var names []string
	for name, extra := range methods {
		if len(extra) > 0 {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		vs.actions = append(vs.actions, methods[name]...)
	}
	allowed := allowedMethods(attrs["http_method_names"])
	filtered := vs.actions[:0]
	for _, a := range vs.actions {
		if allowed != nil && !allowed[a.method] {
			continue
		}
		a.suffix = strings.Replace(a.suffix, "{pk}", "{"+lookup+"}", 1)
		filtered = append(filtered, a)
	}
	vs.actions = filtered
	return vs
}

// DRF checks http_method_names during dispatch, after the router registers
// actions. Only narrow the result for fully literal lists and tuples.
func allowedMethods(value string) map[string]bool {
	list := strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]")
	tuple := strings.HasPrefix(value, "(") && strings.HasSuffix(value, ")")
	if !list && !tuple {
		return nil
	}
	methods := map[string]bool{}
	for _, part := range strings.Split(value[1:len(value)-1], ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !literalMethod.MatchString(part) {
			return nil
		}
		methods[strings.ToUpper(part[1:len(part)-1])] = true
	}
	return methods
}

func extraActions(name, decorator string, custom *actionSource) []viewAction {
	path := name
	if m := actionPath.FindStringSubmatch(decorator); m != nil {
		path = m[1]
	}
	if actionDetail.MatchString(decorator) {
		path = "{pk}/" + path
	}
	methods := []string{"GET"}
	if m := actionMethods.FindStringSubmatch(decorator); m != nil {
		methods = parseHTTPList(strings.ToUpper(m[1]))
	}
	var actions []viewAction
	for _, method := range methods {
		actions = append(actions, viewAction{method, path, name, custom})
	}
	return actions
}
