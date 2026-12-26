package springboot

import (
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser/pathnorm"
)

// ParseChanged extracts endpoints from controllers affected by changed Java files.
func (p *Parser) ParseChanged(srcDir string, changedFiles []string) (*ir.Contract, error) {
	var err error
	srcDir, err = pathnorm.AbsNorm(srcDir)
	if err != nil {
		return nil, err
	}

	resolver := NewResolver()
	if err := resolver.ScanDir(srcDir); err != nil {
		return nil, err
	}

	var dirtyFiles []string
	for _, f := range changedFiles {
		f, err = pathnorm.ChangedFile(srcDir, f)
		if err != nil {
			continue
		}
		low := strings.ToLower(f)
		if !strings.HasSuffix(low, ".java") && !strings.HasSuffix(low, ".kt") {
			continue
		}
		if !pathnorm.FileUnderDir(srcDir, f) {
			continue
		}
		dirtyFiles = append(dirtyFiles, f)
	}
	if len(dirtyFiles) == 0 {
		return &ir.Contract{}, nil
	}

	seeds := map[string]bool{}
	for _, f := range dirtyFiles {
		types, err := resolver.TypesForFile(f)
		if err != nil {
			continue
		}
		for _, td := range types {
			seeds[typeFQCN(td)] = true
		}
	}

	forward := resolver.buildTypeReferences()
	rev := reverseReferences(forward)
	affected := propagateAffected(seeds, rev)

	controllerFiles := map[string]bool{}
	for fqcn := range affected {
		ti := resolver.byFQCN[fqcn]
		if ti == nil {
			continue
		}
		if _, ok := detectControllerMode(ti.Decl, resolver); ok {
			controllerFiles[ti.File] = true
		}
	}

	fileList := make([]string, 0, len(controllerFiles))
	for file := range controllerFiles {
		fileList = append(fileList, file)
	}
	sort.Strings(fileList)

	var all []ir.Endpoint
	for _, file := range fileList {
		types, err := resolver.TypesForFile(file)
		if err != nil {
			continue
		}
		all = append(all, extractContract(types, resolver, file)...)
	}
	for i := range all {
		all[i].Method = strings.ToUpper(all[i].Method)
		all[i].Path = ir.NormalizeHTTPPath(all[i].Path)
	}
	return &ir.Contract{Endpoints: all}, nil
}

func typeFQCN(td *TypeDecl) string {
	if td.Package == "" {
		return td.localName()
	}
	return td.Package + "." + td.localName()
}

func reverseReferences(forward map[string][]string) map[string][]string {
	rev := map[string][]string{}
	for from, tos := range forward {
		for _, to := range tos {
			if to == "" {
				continue
			}
			rev[to] = append(rev[to], from)
		}
	}
	return rev
}

func propagateAffected(seeds map[string]bool, rev map[string][]string) map[string]bool {
	affected := map[string]bool{}
	queue := make([]string, 0, len(seeds))
	for s := range seeds {
		affected[s] = true
		queue = append(queue, s)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, dependent := range rev[cur] {
			if !affected[dependent] {
				affected[dependent] = true
				queue = append(queue, dependent)
			}
		}
	}
	return affected
}

func (r *Resolver) buildTypeReferences() map[string][]string {
	refs := map[string][]string{}
	addRef := func(from, to string) {
		if from == "" || to == "" || from == to {
			return
		}
		list := refs[from]
		for _, x := range list {
			if x == to {
				return
			}
		}
		refs[from] = append(list, to)
	}

	for fqcn, ti := range r.byFQCN {
		imports := ti.Decl.Imports
		star := ti.Decl.StarImports
		pkg := ti.Decl.Package
		var collect func(JavaType)
		collect = func(jt JavaType) {
			if target := r.resolveFQCN(jt, pkg, imports, star); target != "" {
				addRef(fqcn, target)
			}
			for _, arg := range jt.Args {
				collect(arg)
			}
		}
		if ti.Decl.Extends.Name != "" {
			collect(ti.Decl.Extends)
		}
		for _, f := range ti.Decl.Fields {
			collect(f.Type)
		}
		for _, m := range ti.Decl.Methods {
			collect(m.ReturnType)
			for _, p := range m.Params {
				collect(p.Type)
			}
		}
	}
	return refs
}

func (r *Resolver) resolveFQCN(jt JavaType, ctxPkg string, imports map[string]string, star []string) string {
	if mapPrimitive(jt.Name) != "" {
		return ""
	}
	ti := r.ResolveSimple(jt.Name, ctxPkg, imports, star)
	if ti == nil {
		return ""
	}
	return ti.FQCN
}
