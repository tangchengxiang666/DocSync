package django

import (
	"regexp"
	"strings"
)

type viewAction struct{ method, suffix, action string }
type viewSet struct {
	actions    []viewAction
	serializer string
}

var (
	viewSetClass    = regexp.MustCompile(`(?m)^class[ \t]+(\w+)\s*\(([^)]*\b\w*ViewSet\b[^)]*)\)\s*:`)
	viewMethod      = regexp.MustCompile(`^(?:async\s+)?def\s+(\w+)\s*\(`)
	actionDecorator = regexp.MustCompile(`^@(?:\w+\.)*action\s*\(`)
	actionDetail    = regexp.MustCompile(`\bdetail\s*=\s*True\b`)
	actionMethods   = regexp.MustCompile(`\bmethods\s*=\s*[\[(]([^\])]+)[\])]`)
	actionPath      = regexp.MustCompile(`\burl_path\s*=\s*r?['"]([^'"]+)['"]`)
	standardActions = []viewAction{
		{"GET", "", "list"}, {"GET", "{pk}", "retrieve"},
		{"POST", "", "create"}, {"PUT", "{pk}", "update"},
		{"PATCH", "{pk}", "partial_update"}, {"DELETE", "{pk}", "destroy"},
	}
)

// DRF binds a standard route only if its action exists on the viewset.
func collectViewSets(src string) map[string]viewSet {
	out := map[string]viewSet{}
	for _, m := range viewSetClass.FindAllStringSubmatchIndex(src, -1) {
		name, bases := src[m[2]:m[3]], src[m[4]:m[5]]
		implemented := map[string]bool{}
		for _, base := range strings.Split(bases, ",") {
			base = strings.TrimSpace(base)
			switch base[strings.LastIndexByte(base, '.')+1:] {
			case "ModelViewSet":
				for _, a := range standardActions {
					implemented[a.action] = true
				}
			case "ReadOnlyModelViewSet":
				implemented["list"], implemented["retrieve"] = true, true
			case "ListModelMixin":
				implemented["list"] = true
			case "RetrieveModelMixin":
				implemented["retrieve"] = true
			case "CreateModelMixin":
				implemented["create"] = true
			case "UpdateModelMixin":
				implemented["update"], implemented["partial_update"] = true, true
			case "DestroyModelMixin":
				implemented["destroy"] = true
			}
		}
		var vs viewSet
		var pending string
		indent := 0
		body := src[m[1]:]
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
			if actionDecorator.MatchString(trim) {
				pending, _, _ = strings.Cut(trim, "#")
				for body != "" && !strings.HasSuffix(strings.TrimSpace(pending), ")") {
					next, rest, _ := strings.Cut(body, "\n")
					if strings.TrimSpace(next) != "" && len(next)-len(strings.TrimLeft(next, " \t")) < indent {
						break
					}
					body = rest
					next, _, _ = strings.Cut(next, "#")
					pending += " " + strings.TrimSpace(next)
				}
				continue
			}
			if strings.HasPrefix(trim, "@") {
				continue
			}
			if d := viewMethod.FindStringSubmatch(trim); d != nil {
				implemented[d[1]] = true
				if pending != "" {
					vs.actions = append(vs.actions, extraActions(d[1], pending)...)
				}
			}
			if ser := reSerClass.FindStringSubmatch(trim); ser != nil {
				vs.serializer = ser[1]
			}
			pending = ""
		}
		for _, a := range standardActions {
			if implemented[a.action] {
				vs.actions = append(vs.actions, a)
			}
		}
		out[name] = vs
	}
	return out
}

func extraActions(name, decorator string) []viewAction {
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
		actions = append(actions, viewAction{method, path, name})
	}
	return actions
}
