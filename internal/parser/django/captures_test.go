package django

import (
	"strings"
	"testing"
)

func TestBoundedRouteExpansion(t *testing.T) {
	for _, raw := range []string{`/a/(?:a|b){22}/x`, `/a/(?=ab)[a-z]+/x`, `/a/(?:\w+|\d+)/x`, `/a/(?:ab){10000}/x`} {
		paths, x := expandRoute(raw, true, nil)
		if len(paths) == 0 || len(paths) > maxVariants || !x.approximate {
			t.Fatalf("%s: %v", raw, paths)
		}
		for _, path := range paths {
			if !strings.HasPrefix(path, "/a/") || !strings.HasSuffix(path, "/x") || strings.ContainsAny(path, "[]()*?\\") {
				t.Fatalf("invalid fallback: %s", path)
			}
		}
	}
	paths, x := expandRoute("/price/a+b.html", false, nil)
	if len(paths) != 1 || paths[0] != "/price/a+b.html" || x.approximate {
		t.Error(paths)
	}
}
