package nestjs

import "github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"

// OpenAPI path parameters must be required. Emit optional segments as separate
// paths, preferring an explicit handler over a shorter inferred variant.
func expandRouteTemplates(routes []methodRoute) []methodRoute {
	var variants []methodRoute
	for i := range routes {
		paths, patterns := pathnorm.JSTemplates(routes[i].path)
		routes[i].patterns = patterns
		routes[i].path = paths[0]
		for _, path := range paths[1:] {
			r := routes[i]
			r.path = path
			variants = append(variants, r)
		}
	}
	return append(routes, variants...)
}
