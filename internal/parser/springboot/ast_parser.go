package springboot

import (
	"fmt"
	"strings"
)

type Annotation struct {
	Name string
	Args map[string]string
	Raw  []string
	Line int
}

type FieldDecl struct {
	Modifiers []string
	Type      JavaType
	Name      string
	Anns      []Annotation
	Doc       string
	InitExpr  string
	Line      int
}

type ParamDecl struct {
	Modifiers []string
	Anns      []Annotation
	Type      JavaType
	Name      string
}

type MethodDecl struct {
	ResponseCodes []string
	Modifiers     []string
	Anns          []Annotation
	ReturnType    JavaType
	Name          string
	Params        []ParamDecl
	Doc           string
	Line          int
}

type TypeDecl struct {
	Kind          string
	Package       string
	Name          string
	Owner         string      // enclosing type path within Package
	nested        []*TypeDecl // temporary, flattened before caching
	Modifiers     []string
	Anns          []Annotation
	Extends       JavaType
	TypeParams    []string
	EnumConstants []string
	Fields        []FieldDecl
	Methods       []MethodDecl
	Imports       map[string]string
	StarImports   []string
	Line          int
}

type JavaType struct {
	Name      string
	Args      []JavaType
	ArrayDims int
	Raw       string
}

func ParseFile(src, defaultPkg string) (*TypeDecl, []TypeDecl, error) {
	lex := NewLexer(src)
	var toks []Token
	for {
		t := lex.Next()
		toks = append(toks, t)
		if t.Kind == TokenEOF {
			break
		}
	}
	p := &astParser{toks: toks, pos: 0}
	var types []TypeDecl
	pkg := defaultPkg
	fileImports := map[string]string{}
	var starImports []string
	for p.peek().Kind != TokenEOF {
		if p.matchIdent("package") {
			pkg = p.parsePackage()
			continue
		}
		if p.matchIdent("import") {
			p.parseImport(fileImports, &starImports)
			continue
		}
		td, err := p.parseTopLevel(pkg)
		if err != nil {
			return nil, nil, err
		}
		if td != nil {
			types = appendDeclarations(types, td, "", fileImports, starImports)
		}
	}
	if len(types) == 0 {
		return nil, nil, nil
	}
	attachComments(src, types)
	main := types[0]
	return &main, types[1:], nil
}

const maxNestedDepth = 64

func (td *TypeDecl) localName() string {
	if td.Owner != "" {
		return td.Owner + "." + td.Name
	}
	return td.Name
}

// Bind all sibling names before visiting their bodies. A member type can be
// referenced before its declaration and can shadow an outer type or import.
func appendDeclarations(types []TypeDecl, td *TypeDecl, owner string, imports map[string]string, star []string) []TypeDecl {
	td.Owner = owner
	td.Imports = cloneImports(imports)
	td.StarImports = append([]string(nil), star...)
	children := td.nested
	td.nested = nil
	for _, child := range children {
		td.Imports[child.Name] = typeFQCN(td) + "." + child.Name
	}
	types = append(types, *td)
	for _, child := range children {
		types = appendDeclarations(types, child, td.localName(), td.Imports, star)
	}
	return types
}

func cloneImports(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

type astParser struct {
	toks  []Token
	pos   int
	depth int
}

func (p *astParser) peek() Token {
	if p.pos >= len(p.toks) {
		return Token{Kind: TokenEOF}
	}
	return p.toks[p.pos]
}

func (p *astParser) next() Token {
	t := p.peek()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

func (p *astParser) advanceOrBail(prev int) {
	if p.pos == prev {
		p.next()
	}
}

func (p *astParser) matchIdent(s string) bool {
	t := p.peek()
	return t.Kind == TokenIdent && t.Lex == s
}

func (p *astParser) parsePackage() string {
	p.next() // package
	pkg := p.readQualifiedName()
	if p.peek().Kind == TokenSemi {
		p.next()
	}
	return pkg
}

func (p *astParser) parseImport(imports map[string]string, star *[]string) {
	p.next()
	qn := p.readQualifiedName()
	isStar := false
	if p.peek().Kind == TokenDot {
		p.next()
		if p.peek().Kind == TokenOther && p.peek().Lex == "*" {
			p.next()
			isStar = true
			*star = append(*star, qn)
		}
	}
	if !isStar {
		parts := strings.Split(qn, ".")
		imports[parts[len(parts)-1]] = qn
	}
	for p.peek().Kind != TokenSemi && p.peek().Kind != TokenEOF {
		p.next()
	}
	if p.peek().Kind == TokenSemi {
		p.next()
	}
}

func (p *astParser) readQualifiedName() string {
	var b strings.Builder
	if p.peek().Kind == TokenIdent {
		b.WriteString(p.next().Lex)
	}
	for p.peek().Kind == TokenDot && p.pos+1 < len(p.toks) && p.toks[p.pos+1].Kind == TokenIdent {
		p.next()
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(p.next().Lex)
	}
	return b.String()
}

func (p *astParser) isAtInterface() bool {
	return p.peek().Kind == TokenAt && p.peek().Lex == "@interface"
}

func (p *astParser) declarationPrefix() ([]Annotation, []string) {
	var anns []Annotation
	var modifiers []string
	for {
		switch {
		case p.peek().Kind == TokenAt && !p.isAtInterface():
			if ann, err := p.parseAnnotation(); err == nil {
				anns = append(anns, ann)
			}
		case p.peek().Kind == TokenIdent && isModifier(p.peek().Lex):
			modifiers = append(modifiers, p.next().Lex)
		default:
			return anns, modifiers
		}
	}
}

func (p *astParser) parseTopLevel(pkg string) (*TypeDecl, error) {
	anns, mods := p.declarationPrefix()
	return p.parseTypeDeclaration(pkg, anns, mods)
}

func (p *astParser) parseTypeDeclaration(pkg string, classAnns []Annotation, modifiers []string) (*TypeDecl, error) {
	kind := ""
	switch {
	case p.isAtInterface():
		kind = "annotation"
		p.next()
	case p.matchIdent("class"):
		kind = "class"
		p.next()
	case p.matchIdent("interface"):
		kind = "interface"
		p.next()
	case p.matchIdent("enum"):
		kind = "enum"
		p.next()
	case p.matchIdent("record"):
		kind = "record"
		p.next()
	default:
		p.skipBalancedUntilSemiOrType()
		return nil, nil
	}
	nameTok := p.next()
	if nameTok.Kind != TokenIdent {
		return nil, fmt.Errorf("expected type name at line %d", nameTok.Line)
	}
	td := &TypeDecl{
		Kind: kind, Package: pkg, Name: nameTok.Lex,
		Modifiers: modifiers, Anns: classAnns, Line: nameTok.Line,
	}
	if p.peek().Kind == TokenLT {
		td.TypeParams = p.parseTypeParams()
	}
	if p.matchIdent("extends") {
		p.next()
		td.Extends = p.parseType()
	}
	if p.matchIdent("implements") {
		p.skipTypeList()
	}
	if kind == "record" && p.peek().Kind == TokenLParen {
		td.Fields = p.parseRecordComponents()
	}
	if p.peek().Kind == TokenLBrace {
		p.parseClassBody(td)
	}
	return td, nil
}

func (p *astParser) parseRecordComponents() []FieldDecl {
	p.next()
	var fields []FieldDecl
	for p.peek().Kind != TokenRParen && p.peek().Kind != TokenEOF {
		prev := p.pos
		var anns []Annotation
		for p.peek().Kind == TokenAt {
			ann, err := p.parseAnnotation()
			if err == nil {
				anns = append(anns, ann)
			}
		}
		jt := p.parseType()
		name := ""
		if p.peek().Kind == TokenIdent {
			name = p.next().Lex
		}
		fields = append(fields, FieldDecl{Type: jt, Name: name, Anns: anns})
		if p.peek().Kind == TokenComma {
			p.next()
		}
		p.advanceOrBail(prev)
	}
	if p.peek().Kind == TokenRParen {
		p.next()
	}
	return fields
}

func isModifier(s string) bool {
	switch s {
	case "public", "protected", "private", "static", "final", "abstract", "transient", "volatile", "synchronized", "native", "strictfp":
		return true
	}
	return false
}

func (p *astParser) parseClassBody(td *TypeDecl) {
	p.next()
	if td.Kind == "enum" {
		td.EnumConstants = p.parseEnumConstants()
	}
	depth := 1
	for depth > 0 && p.peek().Kind != TokenEOF {
		if p.peek().Kind == TokenRBrace {
			depth--
			if depth == 0 {
				p.next()
				break
			}
		}
		if member, ok := p.tryParseMember(td); ok {
			if member.field != nil {
				td.Fields = append(td.Fields, *member.field)
			}
			if member.method != nil {
				td.Methods = append(td.Methods, *member.method)
			}
			continue
		}
		if p.peek().Kind == TokenLBrace {
			p.skipBlock()
			continue
		}
		p.next()
	}
}

type memberResult struct {
	field  *FieldDecl
	method *MethodDecl
}

func (p *astParser) tryParseMember(td *TypeDecl) (memberResult, bool) {
	start := p.pos
	anns, mods := p.declarationPrefix()
	if p.matchIdent("class") || p.matchIdent("interface") || p.matchIdent("enum") || p.matchIdent("record") || p.isAtInterface() {
		if p.depth >= maxNestedDepth {
			p.skipNestedType()
			return memberResult{}, true
		}
		p.depth++
		child, _ := p.parseTypeDeclaration(td.Package, anns, mods)
		p.depth--
		if child != nil {
			td.nested = append(td.nested, child)
		}
		return memberResult{}, true
	}
	if p.peek().Kind == TokenLT {
		p.parseTypeParams()
	}
	if p.peek().Kind == TokenIdent && p.peek().Lex == td.Name && p.pos+1 < len(p.toks) && p.toks[p.pos+1].Kind == TokenLParen {
		p.next()
		p.next()
		_ = p.parseParams()
		p.skipMethodBody()
		return memberResult{}, true
	}
	if p.peek().Kind == TokenIdent || p.peek().Kind == TokenLT {
		jt := p.parseType()
		if p.peek().Kind == TokenIdent {
			name := p.next().Lex
			switch p.peek().Kind {
			case TokenLParen:
				line := p.toks[p.pos].Line
				md := &MethodDecl{Modifiers: mods, Anns: anns, ReturnType: jt, Name: name, Line: line}
				p.next()
				md.Params = p.parseParams()
				bodyStart := p.pos
				p.skipMethodBody()
				md.ResponseCodes = responseEntityCodes(p.toks[bodyStart:p.pos])
				return memberResult{method: md}, true
			case TokenSemi, TokenEq, TokenComma:
				fd := &FieldDecl{Modifiers: mods, Type: jt, Name: name, Anns: anns, Line: p.toks[start].Line}
				if p.peek().Kind == TokenEq {
					p.next()
					fd.InitExpr = p.readFieldInitExpr()
				}
				p.skipUntilSemi()
				return memberResult{field: fd}, true
			default:
				p.pos = start
				return memberResult{}, false
			}
		}
	}
	p.pos = start
	return memberResult{}, false
}

func (p *astParser) parseParams() []ParamDecl {
	var params []ParamDecl
	for p.peek().Kind != TokenRParen && p.peek().Kind != TokenEOF {
		prev := p.pos
		var anns []Annotation
		for p.peek().Kind == TokenAt {
			ann, _ := p.parseAnnotation()
			anns = append(anns, ann)
		}
		var mods []string
		for p.peek().Kind == TokenIdent && isModifier(p.peek().Lex) {
			mods = append(mods, p.next().Lex)
		}
		jt := p.parseType()
		name := ""
		if p.peek().Kind == TokenIdent {
			name = p.next().Lex
		}
		params = append(params, ParamDecl{Modifiers: mods, Anns: anns, Type: jt, Name: name})
		if p.peek().Kind == TokenComma {
			p.next()
		}
		p.advanceOrBail(prev)
	}
	if p.peek().Kind == TokenRParen {
		p.next()
	}
	return params
}

func (p *astParser) parseType() JavaType {
	if p.peek().Kind == TokenOther && p.peek().Lex == "?" {
		return p.parseWildcard()
	}
	if p.peek().Kind == TokenLT {
		return p.parseGenericType("")
	}
	raw := ""
	var name string
	if p.peek().Kind == TokenIdent {
		name = p.next().Lex
		raw = name
		for p.peek().Kind == TokenDot {
			p.next()
			part := p.next().Lex
			name = name + "." + part
			raw = name
		}
	}
	jt := JavaType{Name: name, Raw: raw}
	if p.peek().Kind == TokenLT {
		prev := p.pos
		p.next()
		for p.peek().Kind != TokenGT && p.peek().Kind != TokenEOF {
			prevInner := p.pos
			jt.Args = append(jt.Args, p.parseType())
			if p.peek().Kind == TokenComma {
				p.next()
			}
			p.advanceOrBail(prevInner)
		}
		if p.peek().Kind == TokenGT {
			p.next()
		}
		jt.Raw = name + genericRaw(jt.Args)
		p.advanceOrBail(prev)
	}
	for p.peek().Kind == TokenLBracket {
		p.next()
		if p.peek().Kind == TokenRBracket {
			p.next()
			jt.ArrayDims++
		}
	}
	if p.peek().Kind == TokenOther && p.peek().Lex == "..." {
		p.next()
		jt.ArrayDims++
	}
	if jt.ArrayDims > 0 {
		jt.Raw = jt.Raw + strings.Repeat("[]", jt.ArrayDims)
	}
	return jt
}

func (p *astParser) parseWildcard() JavaType {
	p.next()
	raw := "?"
	if p.matchIdent("extends") {
		p.next()
		t := p.parseType()
		raw = "? extends " + t.Raw
	} else if p.matchIdent("super") {
		p.next()
		t := p.parseType()
		raw = "? super " + t.Raw
	}
	return JavaType{Name: "?", Raw: raw}
}

func genericRaw(args []JavaType) string {
	if len(args) == 0 {
		return ""
	}
	var parts []string
	for _, a := range args {
		parts = append(parts, a.Raw)
	}
	return "<" + strings.Join(parts, ", ") + ">"
}

func (p *astParser) parseGenericType(prefix string) JavaType {
	p.next()
	var args []JavaType
	for p.peek().Kind != TokenGT && p.peek().Kind != TokenEOF {
		prev := p.pos
		args = append(args, p.parseType())
		if p.peek().Kind == TokenComma {
			p.next()
		}
		p.advanceOrBail(prev)
	}
	if p.peek().Kind == TokenGT {
		p.next()
	}
	return JavaType{Name: prefix, Args: args, Raw: prefix + genericRaw(args)}
}

func (p *astParser) parseTypeParams() []string {
	p.next()
	var params []string
	for p.peek().Kind != TokenGT && p.peek().Kind != TokenEOF {
		prev := p.pos
		if p.peek().Kind == TokenIdent {
			params = append(params, p.next().Lex)
		} else {
			p.next()
		}
		if p.peek().Kind == TokenComma {
			p.next()
		}
		p.advanceOrBail(prev)
	}
	if p.peek().Kind == TokenGT {
		p.next()
	}
	return params
}

func (p *astParser) parseAnnotation() (Annotation, error) {
	t := p.next()
	name := strings.TrimPrefix(t.Lex, "@")
	for p.peek().Kind == TokenDot && p.pos+1 < len(p.toks) && p.toks[p.pos+1].Kind == TokenIdent {
		p.next() // '.'
		name += "." + p.next().Lex
	}
	name = simpleTypeName(name)
	ann := Annotation{Name: name, Args: map[string]string{}, Line: t.Line}
	if p.peek().Kind == TokenLParen {
		p.next()
		ann.Raw = p.parseAnnotationArgs(ann.Args)
		if p.peek().Kind == TokenRParen {
			p.next()
		}
	}
	return ann, nil
}

func (p *astParser) parseAnnotationArgs(m map[string]string) []string {
	var raw []string
	for p.peek().Kind != TokenRParen && p.peek().Kind != TokenEOF {
		prev := p.pos
		key := ""
		if p.peek().Kind == TokenIdent {
			key = p.next().Lex
			if p.peek().Kind != TokenEq {
				val := p.parseAnnotationValue()
				m[""] = strings.TrimSpace(key + val)
				raw = append(raw, m[""])
				if p.peek().Kind == TokenComma {
					p.next()
				}
				p.advanceOrBail(prev)
				continue
			}
			p.next()
		}
		val := p.parseAnnotationValue()
		if key == "" {
			m[""] = val
		} else {
			m[key] = val
		}
		raw = append(raw, val)
		if p.peek().Kind == TokenComma {
			p.next()
		}
		p.advanceOrBail(prev)
	}
	return raw
}

func (p *astParser) parseAnnotationValue() string {
	switch p.peek().Kind {
	case TokenString:
		return p.next().Lex
	case TokenLBrace:
		return p.readBracketed(TokenLBrace, TokenRBrace, '{', '}')
	case TokenLParen:
		return p.readBracketed(TokenLParen, TokenRParen, '(', ')')
	default:
		var b strings.Builder
		depth := 0
		for {
			k := p.peek().Kind
			if k == TokenEOF || (depth == 0 && (k == TokenComma || k == TokenRParen)) {
				break
			}
			if k == TokenLParen {
				depth++
			}
			if k == TokenRParen {
				depth--
			}
			b.WriteString(p.next().Lex)
		}
		return strings.TrimSpace(b.String())
	}
}

func (p *astParser) readBracketed(openKind, closeKind TokenKind, openCh, closeCh byte) string {
	p.next()
	depth := 1
	var b strings.Builder
	b.WriteByte(openCh)
	for depth > 0 && p.peek().Kind != TokenEOF {
		t := p.next()
		if t.Kind == openKind {
			depth++
		}
		if t.Kind == closeKind {
			depth--
		}
		if depth > 0 {
			b.WriteString(t.Lex)
		} else {
			b.WriteByte(closeCh)
		}
	}
	return b.String()
}

func (p *astParser) skipMethodBody() {
	if p.matchIdent("throws") {
		p.next()
		for p.peek().Kind != TokenLBrace && p.peek().Kind != TokenSemi && p.peek().Kind != TokenEOF {
			p.next()
		}
	}
	if p.peek().Kind == TokenSemi {
		p.next()
		return
	}
	if p.peek().Kind == TokenLBrace {
		p.skipBlock()
	}
}

func (p *astParser) skipBlock() {
	if p.peek().Kind != TokenLBrace {
		return
	}
	p.next()
	depth := 1
	for depth > 0 && p.peek().Kind != TokenEOF {
		switch p.peek().Kind {
		case TokenLBrace:
			depth++
		case TokenRBrace:
			depth--
		}
		p.next()
	}
}

func (p *astParser) readFieldInitExpr() string {
	var parts []string
	depth := 0
	for p.peek().Kind != TokenEOF {
		t := p.peek()
		if depth == 0 && (t.Kind == TokenSemi || t.Kind == TokenComma) {
			break
		}
		if t.Kind == TokenLBrace {
			p.skipBlock()
			return ""
		}
		switch t.Kind {
		case TokenLParen, TokenLBracket:
			depth++
		case TokenRParen, TokenRBracket:
			if depth > 0 {
				depth--
			}
		}
		if len(parts) < 64 {
			if t.Kind == TokenString {
				parts = append(parts, `"`+t.Lex+`"`)
			} else {
				parts = append(parts, t.Lex)
			}
		}
		p.next()
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func (p *astParser) skipUntilSemi() {
	for p.peek().Kind != TokenSemi && p.peek().Kind != TokenEOF {
		if p.peek().Kind == TokenLBrace {
			p.skipBlock()
			continue
		}
		p.next()
	}
	if p.peek().Kind == TokenSemi {
		p.next()
	}
}

func (p *astParser) skipTypeList() {
	p.next()
	for p.peek().Kind != TokenLBrace && p.peek().Kind != TokenEOF {
		p.next()
	}
}

func (p *astParser) skipNestedType() {
	for p.peek().Kind != TokenLBrace && p.peek().Kind != TokenEOF {
		p.next()
	}
	p.skipBlock()
}

func (p *astParser) parseEnumConstants() []string {
	var constants []string
	for p.peek().Kind != TokenEOF && p.peek().Kind != TokenRBrace && p.peek().Kind != TokenSemi {
		prev := p.pos
		for p.peek().Kind == TokenAt {
			_, _ = p.parseAnnotation()
		}
		if p.peek().Kind != TokenIdent {
			break
		}
		constants = append(constants, p.next().Lex)
		if p.peek().Kind == TokenLParen {
			p.skipParens()
		}
		if p.peek().Kind == TokenLBrace {
			p.skipBlock()
		}
		if p.peek().Kind == TokenComma {
			p.next()
			continue
		}
		if p.peek().Kind == TokenSemi {
			p.next()
			break
		}
		if p.peek().Kind == TokenRBrace {
			break
		}
		p.advanceOrBail(prev)
	}
	return constants
}

func (p *astParser) skipParens() {
	if p.peek().Kind != TokenLParen {
		return
	}
	depth := 0
	for p.peek().Kind != TokenEOF {
		t := p.next()
		if t.Kind == TokenLParen {
			depth++
		} else if t.Kind == TokenRParen {
			depth--
			if depth <= 0 {
				return
			}
		}
	}
}

func (p *astParser) skipBalancedUntilSemiOrType() {
	for p.peek().Kind != TokenEOF {
		if p.peek().Kind == TokenLBrace {
			p.skipBlock()
			continue
		}
		if p.peek().Kind == TokenSemi {
			p.next()
			return
		}
		p.next()
	}
}
