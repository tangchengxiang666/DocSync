// Package mounts resolves route prefixes across files and nested local routers.
package mounts

import (
	"slices"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Node identifies a file's root router, or a named router within that file.
type Node struct {
	File string
	Name string
}

type mount struct {
	parent Node
	prefix string
}

// Graph records the incoming mounts of each router in declaration order.
type Graph map[Node][]mount

func (g Graph) Add(parent, child Node, prefix string) {
	m := mount{parent, prefix}
	if !slices.Contains(g[child], m) {
		g[child] = append(g[child], m)
	}
}

// Prefixes follows every root path once per distinct prefix. During incremental
// scans, a changed parent affects only the routes mounted through that parent.
func (g Graph) Prefixes(target Node, changed map[string]bool) []string {
	var prefixes []string
	seen := map[string]bool{}
	active := map[Node]bool{}
	var visit func(Node, string, bool)
	visit = func(n Node, suffix string, selected bool) {
		if active[n] {
			return
		}
		selected = selected || changed[n.File]
		if len(g[n]) == 0 {
			if selected && !seen[suffix] {
				seen[suffix] = true
				prefixes = append(prefixes, suffix)
			}
			return
		}
		active[n] = true
		for _, m := range g[n] {
			visit(m.parent, ir.JoinPaths(m.prefix, suffix), selected)
		}
		delete(active, n)
	}
	visit(target, "", changed == nil)
	return prefixes
}
