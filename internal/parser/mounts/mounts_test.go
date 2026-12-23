package mounts

import (
	"slices"
	"testing"
)

func TestPrefixesIgnoreCyclesAndDuplicateMounts(t *testing.T) {
	g := Graph{}
	a, b := Node{File: "a"}, Node{File: "b"}
	g.Add(a, b, "/items")
	g.Add(b, a, "/cycle")
	g.Add(Node{File: "x"}, a, "/v1")
	g.Add(Node{File: "x"}, a, "/v1")
	g.Add(Node{File: "y"}, a, "/v2")
	if got := g.Prefixes(b, nil); !slices.Equal(got, []string{"/v1/items", "/v2/items"}) {
		t.Fatalf("unexpected prefixes: %v", got)
	}
	if got := g.Prefixes(b, map[string]bool{"y": true}); !slices.Equal(got, []string{"/v2/items"}) {
		t.Fatalf("unrelated prefix in incremental scan: %v", got)
	}
}
