package springboot

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

type TypeInfo struct {
	Decl *TypeDecl
	File string
	FQCN string
}

type Resolver struct {
	byFQCN       map[string]*TypeInfo
	bySimple     map[string][]*TypeInfo
	pkgByFile    map[string]string
	fileTypes    map[string][]*TypeDecl
	scannedFiles []string
	unwrap       map[string]int
}

func NewResolver() *Resolver {
	return &Resolver{
		byFQCN:    map[string]*TypeInfo{},
		bySimple:  map[string][]*TypeInfo{},
		pkgByFile: map[string]string{},
		fileTypes: map[string][]*TypeDecl{},
		unwrap: map[string]int{
			"ResponseEntity": 0,
		},
	}
}

var skipScanDirs = map[string]bool{
	".git":         true,
	".idea":        true,
	".gradle":      true,
	".mvn":         true,
	"target":       true,
	"build":        true,
	"out":          true,
	"node_modules": true,
	"dist":         true,
	"vendor":       true,
}

type javaFileMeta struct {
	path    string
	modTime int64
	size    int64
}

func (r *Resolver) ScannedFiles() []string {
	return r.scannedFiles
}

func (r *Resolver) ScanDir(srcDir string) error {
	var files []javaFileMeta
	err := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != srcDir && skipScanDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".java") && !strings.HasSuffix(d.Name(), ".kt") {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		files = append(files, javaFileMeta{
			path:    path,
			modTime: info.ModTime().UnixNano(),
			size:    info.Size(),
		})
		return nil
	})
	if err != nil {
		return err
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].path < files[j].path
	})

	diskCache := loadASTCache(srcDir)
	parsedResults := make([][]*TypeDecl, len(files))
	type parseJob struct {
		idx  int
		meta javaFileMeta
	}
	var misses []parseJob

	for i, fm := range files {
		if cached, ok := r.fileTypes[fm.path]; ok {
			parsedResults[i] = cached
			continue
		}
		if ce, ok := diskCache[fm.path]; ok && ce.ModTimeUnixNano == fm.modTime && ce.Size == fm.size {
			parsedResults[i] = ce.Types
			continue
		}
		misses = append(misses, parseJob{idx: i, meta: fm})
	}

	if len(misses) > 0 {
		workers := runtime.NumCPU()
		if workers < 1 {
			workers = 1
		}
		if workers > len(misses) {
			workers = len(misses)
		}
		jobs := make(chan parseJob, len(misses))
		for _, j := range misses {
			jobs <- j
		}
		close(jobs)

		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for j := range jobs {
					types, parseErr := parseJavaFile(j.meta.path)
					if parseErr == nil {
						parsedResults[j.idx] = types
					}
				}
			}()
		}
		wg.Wait()
	}

	newCache := make(map[string]astCacheEntry, len(files))
	r.scannedFiles = make([]string, 0, len(files))
	for i, fm := range files {
		r.scannedFiles = append(r.scannedFiles, fm.path)
		types := parsedResults[i]
		if types == nil {
			continue
		}
		r.fileTypes[fm.path] = types
		newCache[fm.path] = astCacheEntry{
			ModTimeUnixNano: fm.modTime,
			Size:            fm.size,
			Types:           types,
		}
		for _, td := range types {
			fqcn := typeFQCN(td)
			ti := &TypeInfo{Decl: td, File: fm.path, FQCN: fqcn}
			r.byFQCN[fqcn] = ti
			r.bySimple[td.localName()] = append(r.bySimple[td.localName()], ti)
			r.pkgByFile[fm.path] = td.Package
		}
	}

	if len(misses) > 0 || len(newCache) != len(diskCache) {
		saveASTCache(srcDir, newCache)
	}
	return nil
}

func parseJavaFile(path string) ([]*TypeDecl, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(strings.ToLower(path), ".kt") {
		return ParseKotlinFile(string(data), ""), nil
	}
	main, rest, err := ParseFile(string(data), "")
	if err != nil {
		return nil, err
	}
	var out []*TypeDecl
	if main != nil {
		td := *main
		out = append(out, &td)
	}
	for i := range rest {
		td := rest[i]
		out = append(out, &td)
	}
	return out, nil
}

func (r *Resolver) parseFileCached(path string) ([]*TypeDecl, error) {
	if cached, ok := r.fileTypes[path]; ok {
		return cached, nil
	}
	out, err := parseJavaFile(path)
	if err != nil {
		return nil, err
	}
	r.fileTypes[path] = out
	return out, nil
}

func (r *Resolver) TypesForFile(path string) ([]*TypeDecl, error) {
	return r.parseFileCached(path)
}

func (r *Resolver) ResolveSimple(name string, ctxPkg string, imports map[string]string, star []string) *TypeInfo {
	outer, _, qualified := strings.Cut(name, ".")
	if qualified && r.byFQCN[name] != nil {
		return r.byFQCN[name]
	}
	if imp, ok := imports[outer]; ok {
		// Both "import pkg.Outer" + Outer.Inner and direct imports of
		// Inner must resolve within the declaring package.
		return r.byFQCN[imp+name[len(outer):]]
	}
	local := name
	if ctxPkg != "" {
		local = ctxPkg + "." + name
	}
	if ti := r.byFQCN[local]; ti != nil {
		return ti
	}
	for _, pkg := range star {
		if ti := r.byFQCN[pkg+"."+name]; ti != nil {
			return ti
		}
	}
	if list := r.bySimple[name]; !qualified && len(list) == 1 {
		return list[0]
	}
	return nil
}

func simpleTypeName(name string) string {
	if idx := strings.LastIndex(name, "."); idx >= 0 {
		return name[idx+1:]
	}
	return name
}

func (r *Resolver) JavaTypeToSchema(jt JavaType, ctxPkg string, imports map[string]string, star []string, visited map[string]bool, depth int) *ir.Schema {
	if depth > 32 {
		return &ir.Schema{Type: "object"}
	}
	if visited == nil {
		visited = map[string]bool{}
	}
	jt = r.unwrapGenerics(jt)
	if jt.ArrayDims > 0 {
		inner := jt
		inner.ArrayDims--
		return &ir.Schema{Type: "array", Items: r.JavaTypeToSchema(inner, ctxPkg, imports, star, visited, depth+1)}
	}
	if isArrayType(jt.Name) {
		if len(jt.Args) == 0 {
			return &ir.Schema{Type: "array", Items: &ir.Schema{Type: "any"}}
		}
		return &ir.Schema{Type: "array", Items: r.JavaTypeToSchema(jt.Args[0], ctxPkg, imports, star, copyVisited(visited), depth+1)}
	}
	switch simpleTypeName(jt.Name) {
	case "any", "Any", "Void", "void", "Unit", "?":
		return &ir.Schema{Type: "any"}
	}
	if ti := r.ResolveSimple(jt.Name, ctxPkg, imports, star); ti != nil && ti.Decl.Kind == "enum" {
		s := &ir.Schema{Type: "string"}
		if len(ti.Decl.EnumConstants) > 0 {
			s.Enum = append([]string(nil), ti.Decl.EnumConstants...)
		}
		return s
	}
	switch mapPrimitive(jt.Name) {
	case "string":
		return &ir.Schema{Type: "string", Format: stringFormat(jt.Name)}
	case "integer":
		return &ir.Schema{Type: "integer", Format: intFormat(jt.Name)}
	case "number":
		return &ir.Schema{Type: "number"}
	case "boolean":
		return &ir.Schema{Type: "boolean"}
	case "object":
		if isMapOrObject(jt.Name) {
			if len(jt.Args) == 2 {
				return &ir.Schema{Type: "object", AdditionalProperties: r.JavaTypeToSchema(jt.Args[1], ctxPkg, imports, star, copyVisited(visited), depth+1)}
			}
			return &ir.Schema{Type: "object"}
		}
	}
	ti := r.ResolveSimple(jt.Name, ctxPkg, imports, star)
	if ti == nil {
		return &ir.Schema{Type: "object", Description: jt.Raw}
	}
	key := ti.FQCN
	schemaName := ""
	if len(ti.Decl.TypeParams) == 0 {
		schemaName = ti.Decl.localName()
		if len(r.bySimple[schemaName]) > 1 {
			schemaName = ti.FQCN
		}
	}
	if visited[key] {
		return &ir.Schema{Name: schemaName, Type: "object", Description: ti.FQCN}
	}
	visited[key] = true
	defer delete(visited, key)

	subst := map[string]JavaType{}
	if len(jt.Args) > 0 && len(ti.Decl.TypeParams) > 0 {
		for i, tp := range ti.Decl.TypeParams {
			if i < len(jt.Args) {
				subst[tp] = jt.Args[i]
			}
		}
	}

	props := map[string]*ir.Schema{}
	var required []string
	effImports := mergeImportMaps(ti.Decl.Imports, imports)
	effStar := mergeStarImports(ti.Decl.StarImports, star)
	fields := r.collectFields(ti, subst, effImports, effStar, visited, depth+1)
	for _, fd := range fields {
		if fieldIgnored(fd) {
			continue
		}
		propName := fieldJSONName(fd)
		sch := r.JavaTypeToSchema(fd.Type, ti.Decl.Package, effImports, effStar, copyVisited(visited), depth+1)
		sch.Description = fieldDescription(fd)
		sch.Required = fieldRequired(fd)
		applyFieldConstraints(fd, sch)
		props[propName] = sch
		if sch.Required {
			required = append(required, propName)
		}
	}
	for _, n := range required {
		if p, ok := props[n]; ok {
			p.Required = true
		}
	}
	return &ir.Schema{Name: schemaName, Type: "object", Properties: props}
}

func isMapOrObject(name string) bool {
	switch simpleTypeName(name) {
	case "Map", "MutableMap", "Object":
		return true
	}
	return name == "java.lang.Object"
}

func copyVisited(v map[string]bool) map[string]bool {
	out := make(map[string]bool, len(v))
	for k, val := range v {
		out[k] = val
	}
	return out
}

func substituteType(jt JavaType, subst map[string]JavaType) JavaType {
	if t, ok := subst[jt.Name]; ok && len(jt.Args) == 0 {
		t.ArrayDims += jt.ArrayDims
		return t
	}
	if len(jt.Args) == 0 {
		return jt
	}
	var args []JavaType
	for _, a := range jt.Args {
		args = append(args, substituteType(a, subst))
	}
	jt.Args = args
	return jt
}

func mergeImportMaps(decl, caller map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range caller {
		out[k] = v
	}
	for k, v := range decl {
		out[k] = v
	}
	return out
}

func mergeStarImports(decl, caller []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range decl {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range caller {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func (r *Resolver) collectFields(ti *TypeInfo, subst map[string]JavaType, imports map[string]string, star []string, visited map[string]bool, depth int) map[string]FieldDecl {
	out := map[string]FieldDecl{}
	effImports := mergeImportMaps(ti.Decl.Imports, imports)
	effStar := mergeStarImports(ti.Decl.StarImports, star)
	if ti.Decl.Extends.Name != "" {
		parentJT := substituteType(ti.Decl.Extends, subst)
		parent := r.ResolveSimple(parentJT.Name, ti.Decl.Package, effImports, effStar)
		if parent != nil && depth < 32 {
			parentSubst := map[string]JavaType{}
			if len(parentJT.Args) > 0 && len(parent.Decl.TypeParams) > 0 {
				for i, tp := range parent.Decl.TypeParams {
					if i < len(parentJT.Args) {
						parentSubst[tp] = parentJT.Args[i]
					}
				}
			}
			pImports := mergeImportMaps(parent.Decl.Imports, effImports)
			pStar := mergeStarImports(parent.Decl.StarImports, effStar)
			pKey := parent.FQCN
			if !visited[pKey] {
				visited[pKey] = true
				for k, v := range r.collectFields(parent, parentSubst, pImports, pStar, visited, depth+1) {
					out[k] = v
				}
				delete(visited, pKey)
			}
		}
	}
	for _, f := range ti.Decl.Fields {
		if containsMod(f.Modifiers, "static") || containsMod(f.Modifiers, "transient") {
			continue
		}
		f.Type = substituteType(f.Type, subst)
		out[f.Name] = f
	}
	return out
}

func (r *Resolver) unwrapGenerics(jt JavaType) JavaType {
	for {
		base := simpleTypeName(jt.Name)
		if i, ok := r.unwrap[base]; ok && len(jt.Args) > i {
			jt = jt.Args[i]
			continue
		}
		break
	}
	return jt
}

func mapPrimitive(name string) string {
	switch simpleTypeName(name) {
	case "String", "CharSequence", "LocalDateTime", "LocalDate", "LocalTime", "Instant", "ZonedDateTime", "Date", "UUID":
		return "string"
	case "int", "Int", "Integer", "long", "Long", "short", "Short", "byte", "Byte", "BigInteger":
		return "integer"
	case "float", "Float", "double", "Double", "BigDecimal":
		return "number"
	case "boolean", "Boolean":
		return "boolean"
	case "List", "MutableList", "Set", "MutableSet", "Collection", "Array":
		return "array"
	case "Map", "MutableMap", "Object":
		return "object"
	}
	return ""
}

func isArrayType(name string) bool {
	switch simpleTypeName(name) {
	case "List", "MutableList", "Set", "MutableSet", "Collection", "Array":
		return true
	}
	return false
}

func stringFormat(name string) string {
	switch simpleTypeName(name) {
	case "UUID":
		return "uuid"
	case "LocalDateTime", "Instant", "ZonedDateTime", "Date":
		return "date-time"
	case "LocalDate":
		return "date"
	case "LocalTime":
		return "time"
	}
	return ""
}

func intFormat(name string) string {
	switch simpleTypeName(name) {
	case "Long", "long", "BigInteger":
		return "int64"
	case "Integer", "int":
		return "int32"
	}
	return ""
}

func fieldIgnored(f FieldDecl) bool {
	if containsMod(f.Modifiers, "transient") {
		return true
	}
	for _, ann := range f.Anns {
		switch ann.Name {
		case "JsonIgnore":
			if v, ok := ann.Args["value"]; ok && strings.Contains(strings.ToLower(v), "false") {
				continue
			}
			return true
		case "JSONField":
			if v, ok := ann.Args["serialize"]; ok && strings.Contains(strings.ToLower(v), "false") {
				return true
			}
		}
	}
	return false
}

// ResolveConstExpr evaluates static String constant references and '+' concatenations
// such as `PushApiConstants.INNER_SEND_PATH` or `PREFIX + "/send"`.
func (r *Resolver) ResolveConstExpr(raw string, ctx *TypeDecl, depth int) (string, bool) {
	if depth > 8 {
		return "", false
	}
	expr := strings.TrimSpace(raw)
	if expr == "" {
		return "", false
	}
	if strings.HasPrefix(expr, "/") && !strings.Contains(expr, "+") {
		return expr, true
	}
	parts := splitPlusExpr(expr)
	if len(parts) == 0 {
		return "", false
	}
	var b strings.Builder
	for _, part := range parts {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if len(p) >= 2 && ((p[0] == '"' && p[len(p)-1] == '"') || (p[0] == '\'' && p[len(p)-1] == '\'')) {
			b.WriteString(p[1 : len(p)-1])
			continue
		}
		if strings.HasPrefix(p, "/") {
			b.WriteString(p)
			continue
		}
		val, ok := r.lookupConstValue(p, ctx, depth+1)
		if !ok {
			return "", false
		}
		b.WriteString(val)
	}
	return b.String(), true
}

func (r *Resolver) lookupConstValue(ident string, ctx *TypeDecl, depth int) (string, bool) {
	clean := strings.ReplaceAll(ident, " ", "")
	if dot := strings.LastIndex(clean, "."); dot > 0 {
		typeName := clean[:dot]
		fieldName := clean[dot+1:]
		var ctxPkg string
		var imports map[string]string
		var star []string
		if ctx != nil {
			ctxPkg = ctx.Package
			imports = ctx.Imports
			star = ctx.StarImports
		}
		ti := r.ResolveSimple(typeName, ctxPkg, imports, star)
		if ti == nil {
			return "", false
		}
		return r.evalFieldInType(ti.Decl, fieldName, depth)
	}
	if ctx != nil {
		if v, ok := r.evalFieldInType(ctx, clean, depth); ok {
			return v, true
		}
		if imp, ok := ctx.Imports[clean]; ok {
			if dot := strings.LastIndex(imp, "."); dot > 0 {
				if ti := r.byFQCN[imp[:dot]]; ti != nil {
					if v, ok := r.evalFieldInType(ti.Decl, imp[dot+1:], depth); ok {
						return v, true
					}
				}
			}
		}
	}
	return "", false
}

func (r *Resolver) evalFieldInType(td *TypeDecl, fieldName string, depth int) (string, bool) {
	if td == nil {
		return "", false
	}
	for _, f := range td.Fields {
		if f.Name == fieldName && strings.TrimSpace(f.InitExpr) != "" {
			return r.ResolveConstExpr(f.InitExpr, td, depth+1)
		}
	}
	if td.Extends.Name != "" {
		if parent := r.ResolveSimple(td.Extends.Name, td.Package, td.Imports, td.StarImports); parent != nil {
			return r.evalFieldInType(parent.Decl, fieldName, depth+1)
		}
	}
	return "", false
}

func splitPlusExpr(expr string) []string {
	var parts []string
	var cur strings.Builder
	inQuote := byte(0)
	escaped := false
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if inQuote != 0 {
			cur.WriteByte(ch)
			if ch == '\\' {
				escaped = true
			} else if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			cur.WriteByte(ch)
			continue
		}
		if ch == '+' {
			parts = append(parts, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	return parts
}

func fieldJSONName(f FieldDecl) string {
	for _, ann := range f.Anns {
		if ann.Name == "JsonProperty" || ann.Name == "JSONField" {
			if v, ok := ann.Args["name"]; ok && trimQuotes(v) != "" {
				return trimQuotes(v)
			}
			if v, ok := ann.Args[""]; ok && trimQuotes(v) != "" {
				return trimQuotes(v)
			}
			if v, ok := ann.Args["value"]; ok && trimQuotes(v) != "" {
				return trimQuotes(v)
			}
		}
		if ann.Name == "Schema" {
			if v, ok := ann.Args["name"]; ok && trimQuotes(v) != "" {
				return trimQuotes(v)
			}
		}
	}
	return f.Name
}

func applyFieldConstraints(f FieldDecl, sch *ir.Schema) {
	if sch == nil {
		return
	}
	for _, ann := range f.Anns {
		switch ann.Name {
		case "Schema":
			if v, ok := ann.Args["example"]; ok {
				if ex := trimQuotes(v); ex != "" {
					sch.Example = ex
				}
			}
		case "Size", "Length":
			if v, ok := ann.Args["min"]; ok {
				if n, err := strconv.Atoi(trimQuotes(v)); err == nil {
					sch.MinLength = &n
				}
			}
			if v, ok := ann.Args["max"]; ok {
				if n, err := strconv.Atoi(trimQuotes(v)); err == nil {
					sch.MaxLength = &n
				}
			}
		case "Min", "DecimalMin":
			raw := ann.Args["value"]
			if raw == "" {
				raw = ann.Args[""]
			}
			if num, err := parseFloatConst(raw); err == nil {
				sch.Minimum = &num
			}
		case "Max", "DecimalMax":
			raw := ann.Args["value"]
			if raw == "" {
				raw = ann.Args[""]
			}
			if num, err := parseFloatConst(raw); err == nil {
				sch.Maximum = &num
			}
		case "Pattern":
			if v, ok := ann.Args["regexp"]; ok {
				if rx := trimQuotes(v); rx != "" {
					sch.Pattern = rx
				}
			}
		}
	}
}

func parseFloatConst(raw string) (float64, error) {
	s := strings.TrimRight(trimQuotes(raw), "lLfFdD")
	return strconv.ParseFloat(strings.TrimSpace(s), 64)
}

func fieldRequired(f FieldDecl) bool {
	for _, ann := range f.Anns {
		switch ann.Name {
		case "NotNull", "NotBlank", "NotEmpty":
			return true
		case "Schema":
			if strings.Contains(ann.Args["required"], "true") || strings.Contains(ann.Args["requiredMode"], "REQUIRED") {
				return true
			}
		}
	}
	return false
}

func annotationString(anns []Annotation, name, key string) string {
	for _, ann := range anns {
		if ann.Name == name {
			if v, ok := ann.Args[key]; ok {
				return trimQuotes(v)
			}
		}
	}
	return ""
}

func containsMod(mods []string, m string) bool {
	for _, x := range mods {
		if x == m {
			return true
		}
	}
	return false
}

func trimQuotes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') {
		return strings.Trim(s, "\"'")
	}
	return s
}
