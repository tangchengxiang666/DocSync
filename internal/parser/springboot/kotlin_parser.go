package springboot

import (
	"strings"
)

// ParseKotlinFile parses Kotlin (.kt) Spring Boot controllers, data classes, enums, and annotations
// into the shared TypeDecl IR so Spring Kotlin reuses full type resolution, constraints, and diffing.
func ParseKotlinFile(src, defaultPkg string) []*TypeDecl {
	lex := NewLexer(src)
	var toks []Token
	for {
		t := lex.Next()
		toks = append(toks, t)
		if t.Kind == TokenEOF {
			break
		}
	}
	kp := &ktParser{toks: toks}
	pkg := defaultPkg
	imports := map[string]string{}
	var starImports []string
	var types []TypeDecl

	for kp.peek().Kind != TokenEOF {
		if kp.matchIdent("package") {
			kp.next()
			pkg = kp.readQualifiedName()
			if kp.peek().Kind == TokenSemi {
				kp.next()
			}
			continue
		}
		if kp.matchIdent("import") {
			kp.next()
			qn := kp.readQualifiedName()
			if kp.peek().Kind == TokenDot {
				kp.next()
				if kp.peek().Kind == TokenOther && kp.peek().Lex == "*" {
					kp.next()
					starImports = append(starImports, qn)
				}
			} else if qn != "" {
				alias := ""
				if kp.matchIdent("as") {
					kp.next()
					if kp.peek().Kind == TokenIdent {
						alias = kp.next().Lex
					}
				}
				parts := strings.Split(qn, ".")
				key := parts[len(parts)-1]
				if alias != "" {
					key = alias
				}
				imports[key] = qn
			}
			if kp.peek().Kind == TokenSemi {
				kp.next()
			}
			continue
		}
		td := kp.parseTopLevel(pkg)
		if td != nil {
			types = appendDeclarations(types, td, "", imports, starImports)
		}
	}
	if len(types) == 0 {
		return nil
	}
	attachComments(src, types)
	out := make([]*TypeDecl, len(types))
	for i := range types {
		td := types[i]
		out[i] = &td
	}
	return out
}

type ktParser struct {
	toks  []Token
	pos   int
	depth int
}

func (p *ktParser) peek() Token {
	if p.pos >= len(p.toks) {
		return Token{Kind: TokenEOF}
	}
	return p.toks[p.pos]
}

func (p *ktParser) next() Token {
	t := p.peek()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

func (p *ktParser) matchIdent(s string) bool {
	t := p.peek()
	return t.Kind == TokenIdent && t.Lex == s
}

func (p *ktParser) readQualifiedName() string {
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

func (p *ktParser) parseAnnotations() []Annotation {
	var anns []Annotation
	for p.peek().Kind == TokenAt {
		ann := p.parseOneAnnotation()
		if ann.Name != "" {
			anns = append(anns, ann)
		}
	}
	return anns
}

func (p *ktParser) parseOneAnnotation() Annotation {
	atTok := p.next() // '@Name'
	name := strings.TrimPrefix(atTok.Lex, "@")
	if p.peek().Kind == TokenDot {
		for p.peek().Kind == TokenDot && p.pos+1 < len(p.toks) && p.toks[p.pos+1].Kind == TokenIdent {
			p.next()
			name += "." + p.next().Lex
		}
	}
	// Handle Kotlin use-site target, e.g. @field:NotBlank or @param:RequestBody
	if p.peek().Kind == TokenColon {
		p.next()
		name = p.readQualifiedName()
	}
	ann := Annotation{Name: simpleTypeName(name), Args: map[string]string{}, Line: atTok.Line}
	if p.peek().Kind != TokenLParen {
		return ann
	}
	p.next() // '('
	depth := 1
	var cur strings.Builder
	var parts []string
	for p.peek().Kind != TokenEOF && depth > 0 {
		t := p.next()
		switch t.Kind {
		case TokenLParen, TokenLBrace, TokenLBracket:
			depth++
			cur.WriteString(t.Lex)
		case TokenRParen, TokenRBrace, TokenRBracket:
			depth--
			if depth == 0 {
				if s := strings.TrimSpace(cur.String()); s != "" {
					parts = append(parts, s)
				}
			} else {
				cur.WriteString(t.Lex)
			}
		case TokenComma:
			if depth == 1 {
				if s := strings.TrimSpace(cur.String()); s != "" {
					parts = append(parts, s)
				}
				cur.Reset()
			} else {
				cur.WriteString(t.Lex)
			}
		default:
			cur.WriteString(t.Lex)
		}
	}
	for _, part := range parts {
		if eq := strings.IndexByte(part, '='); eq > 0 && !strings.HasPrefix(strings.TrimSpace(part), `"`) {
			k := strings.TrimSpace(part[:eq])
			v := strings.TrimSpace(part[eq+1:])
			ann.Args[k] = v
		} else if ann.Args[""] == "" {
			ann.Args[""] = strings.TrimSpace(part)
		}
	}
	return ann
}

func isKtModifier(s string) bool {
	switch s {
	case "public", "private", "protected", "internal", "open", "final", "abstract",
		"sealed", "data", "inner", "inline", "value", "suspend", "override", "lateinit", "const":
		return true
	}
	return false
}

func (p *ktParser) parseTopLevel(pkg string) *TypeDecl {
	prev := p.pos
	anns := p.parseAnnotations()
	isEnum := false
	isAnnotation := false
	var mods []string
	for p.peek().Kind == TokenIdent {
		lex := p.peek().Lex
		if lex == "enum" {
			isEnum = true
			p.next()
			continue
		}
		if lex == "annotation" {
			isAnnotation = true
			p.next()
			continue
		}
		if isKtModifier(lex) {
			mods = append(mods, p.next().Lex)
			continue
		}
		break
	}
	kind := ""
	switch {
	case p.matchIdent("class"):
		p.next()
		switch {
		case isAnnotation:
			kind = "annotation"
		case isEnum:
			kind = "enum"
		default:
			kind = "class"
		}
	case p.matchIdent("interface"):
		p.next()
		kind = "interface"
	case p.matchIdent("object"):
		p.next()
		kind = "class"
	default:
		if p.pos == prev {
			p.next()
		}
		return nil
	}
	nameTok := p.next()
	if nameTok.Kind != TokenIdent {
		return nil
	}
	td := &TypeDecl{
		Kind:      kind,
		Package:   pkg,
		Name:      nameTok.Lex,
		Modifiers: mods,
		Anns:      anns,
		Line:      nameTok.Line,
	}
	if p.peek().Kind == TokenLT {
		td.TypeParams = p.parseTypeParams()
	}
	// Primary constructor (data class / class properties)
	if p.peek().Kind == TokenLParen {
		td.Fields = append(td.Fields, p.parsePrimaryCtorFields()...)
	}
	// Optional supertype `: BaseClass(...)`
	if p.peek().Kind == TokenColon {
		p.next()
		superType := p.parseKtType()
		if superType.Name != "" {
			td.Extends = superType
		}
		// Skip constructor args or additional interfaces until '{' or next top-level
		for p.peek().Kind != TokenEOF && p.peek().Kind != TokenLBrace {
			if p.peek().Kind == TokenLParen {
				p.skipBalanced(TokenLParen, TokenRParen)
				continue
			}
			if p.peek().Kind == TokenComma {
				p.next()
				_ = p.parseKtType()
				continue
			}
			break
		}
	}
	if p.peek().Kind == TokenLBrace {
		p.parseClassBody(td)
	}
	return td
}

func (p *ktParser) parseTypeParams() []string {
	p.next() // '<'
	var out []string
	depth := 1
	for p.peek().Kind != TokenEOF && depth > 0 {
		t := p.next()
		if t.Kind == TokenLT {
			depth++
		} else if t.Kind == TokenGT {
			depth--
		} else if depth == 1 && t.Kind == TokenIdent && t.Lex != "in" && t.Lex != "out" && t.Lex != "reified" {
			out = append(out, t.Lex)
		}
	}
	return out
}

func (p *ktParser) parsePrimaryCtorFields() []FieldDecl {
	p.next() // '('
	var fields []FieldDecl
	for p.peek().Kind != TokenEOF && p.peek().Kind != TokenRParen {
		prev := p.pos
		anns := p.parseAnnotations()
		isProp := false
		for p.peek().Kind == TokenIdent {
			lex := p.peek().Lex
			if lex == "val" || lex == "var" {
				isProp = true
				p.next()
				continue
			}
			if isKtModifier(lex) {
				p.next()
				continue
			}
			break
		}
		if p.peek().Kind == TokenIdent {
			nameTok := p.next()
			var jt JavaType
			if p.peek().Kind == TokenColon {
				p.next()
				jt = p.parseKtType()
			}
			// Skip default value `= ...`
			if p.peek().Kind == TokenEq {
				p.next()
				p.skipExprUntilCommaOrRParen()
			}
			if isProp {
				fields = append(fields, FieldDecl{
					Type: jt,
					Name: nameTok.Lex,
					Anns: anns,
					Line: nameTok.Line,
				})
			}
		}
		if p.peek().Kind == TokenComma {
			p.next()
		}
		if p.pos == prev {
			p.next()
		}
	}
	if p.peek().Kind == TokenRParen {
		p.next()
	}
	return fields
}

func (p *ktParser) parseClassBody(td *TypeDecl) {
	p.next() // '{'
	if td.Kind == "enum" {
		td.EnumConstants = p.parseEnumConstants()
	}
	for p.peek().Kind != TokenEOF && p.peek().Kind != TokenRBrace {
		prev := p.pos
		anns := p.parseAnnotations()
		var mods []string
		for p.peek().Kind == TokenIdent && isKtModifier(p.peek().Lex) {
			mods = append(mods, p.next().Lex)
		}
		switch {
		case p.startsType():
			if p.depth >= maxNestedDepth {
				p.next()
				continue
			}
			p.pos = prev
			p.depth++
			child := p.parseTopLevel(td.Package)
			p.depth--
			if child != nil {
				td.nested = append(td.nested, child)
			}
		case p.matchIdent("fun"):
			if m := p.parseFun(anns, mods); m != nil {
				td.Methods = append(td.Methods, *m)
			}
		case p.matchIdent("val") || p.matchIdent("var"):
			p.next()
			if p.peek().Kind == TokenIdent {
				nameTok := p.next()
				var jt JavaType
				if p.peek().Kind == TokenColon {
					p.next()
					jt = p.parseKtType()
				}
				initExpr := ""
				if p.peek().Kind == TokenEq {
					p.next()
					initExpr = p.readSimpleInitExpr()
				}
				td.Fields = append(td.Fields, FieldDecl{
					Modifiers: mods,
					Type:      jt,
					Name:      nameTok.Lex,
					Anns:      anns,
					InitExpr:  initExpr,
					Line:      nameTok.Line,
				})
			}
		case p.matchIdent("companion"):
			p.next()
			if p.matchIdent("object") {
				p.next()
			}
			if p.peek().Kind == TokenLBrace {
				p.parseCompanionConstants(td)
			}
		case p.peek().Kind == TokenLBrace:
			p.skipBalanced(TokenLBrace, TokenRBrace)
		default:
			if p.pos == prev {
				p.next()
			}
		}
	}
	if p.peek().Kind == TokenRBrace {
		p.next()
	}
}

func (p *ktParser) parseCompanionConstants(td *TypeDecl) {
	p.next() // '{'
	for p.peek().Kind != TokenEOF && p.peek().Kind != TokenRBrace {
		prev := p.pos
		for p.peek().Kind == TokenIdent && isKtModifier(p.peek().Lex) {
			p.next()
		}
		if p.matchIdent("val") || p.matchIdent("var") {
			p.next()
			if p.peek().Kind == TokenIdent {
				nameTok := p.next()
				if p.peek().Kind == TokenColon {
					p.next()
					_ = p.parseKtType()
				}
				initExpr := ""
				if p.peek().Kind == TokenEq {
					p.next()
					initExpr = p.readSimpleInitExpr()
				}
				td.Fields = append(td.Fields, FieldDecl{
					Modifiers: []string{"static", "final"},
					Name:      nameTok.Lex,
					InitExpr:  initExpr,
					Line:      nameTok.Line,
				})
			}
			continue
		}
		if p.peek().Kind == TokenLBrace {
			p.skipBalanced(TokenLBrace, TokenRBrace)
			continue
		}
		if p.pos == prev {
			p.next()
		}
	}
	if p.peek().Kind == TokenRBrace {
		p.next()
	}
}

func (p *ktParser) parseEnumConstants() []string {
	var constants []string
	for p.peek().Kind != TokenEOF && p.peek().Kind != TokenRBrace && p.peek().Kind != TokenSemi {
		prev := p.pos
		_ = p.parseAnnotations()
		if p.peek().Kind != TokenIdent {
			break
		}
		constants = append(constants, p.next().Lex)
		if p.peek().Kind == TokenLParen {
			p.skipBalanced(TokenLParen, TokenRParen)
		}
		if p.peek().Kind == TokenLBrace {
			p.skipBalanced(TokenLBrace, TokenRBrace)
		}
		if p.peek().Kind == TokenComma {
			p.next()
			continue
		}
		if p.peek().Kind == TokenSemi {
			p.next()
			break
		}
		if p.pos == prev {
			break
		}
	}
	return constants
}

func (p *ktParser) parseFun(anns []Annotation, mods []string) *MethodDecl {
	funTok := p.next() // 'fun'
	if p.peek().Kind == TokenLT {
		_ = p.parseTypeParams()
	}
	if p.peek().Kind != TokenIdent {
		return nil
	}
	nameTok := p.next()
	var params []ParamDecl
	if p.peek().Kind == TokenLParen {
		params = p.parseFunParams()
	}
	var retType JavaType
	if p.peek().Kind == TokenColon {
		p.next()
		retType = p.parseKtType()
	}
	bodyStart := p.pos
	if p.peek().Kind == TokenLBrace {
		p.skipBalanced(TokenLBrace, TokenRBrace)
	} else if p.peek().Kind == TokenEq {
		p.next()
		p.skipSingleExprBody()
	}
	return &MethodDecl{
		ResponseCodes: responseEntityCodes(p.toks[bodyStart:p.pos]),
		Modifiers:     mods,
		Anns:          anns,
		ReturnType:    retType,
		Name:          nameTok.Lex,
		Params:        params,
		Line:          funTok.Line,
	}
}

func (p *ktParser) parseFunParams() []ParamDecl {
	p.next() // '('
	var params []ParamDecl
	for p.peek().Kind != TokenEOF && p.peek().Kind != TokenRParen {
		prev := p.pos
		anns := p.parseAnnotations()
		for p.peek().Kind == TokenIdent && (p.peek().Lex == "vararg" || p.peek().Lex == "noinline" || p.peek().Lex == "crossinline") {
			p.next()
		}
		if p.peek().Kind == TokenIdent {
			name := p.next().Lex
			var jt JavaType
			if p.peek().Kind == TokenColon {
				p.next()
				jt = p.parseKtType()
			}
			if p.peek().Kind == TokenEq {
				p.next()
				p.skipExprUntilCommaOrRParen()
			}
			params = append(params, ParamDecl{Anns: anns, Type: jt, Name: name})
		}
		if p.peek().Kind == TokenComma {
			p.next()
		}
		if p.pos == prev {
			p.next()
		}
	}
	if p.peek().Kind == TokenRParen {
		p.next()
	}
	return params
}

func (p *ktParser) parseKtType() JavaType {
	name := p.readQualifiedName()
	jt := JavaType{Name: name, Raw: name}
	if p.peek().Kind == TokenLT {
		p.next()
		for p.peek().Kind != TokenEOF && p.peek().Kind != TokenGT {
			if p.matchIdent("out") || p.matchIdent("in") {
				p.next()
			}
			if p.peek().Kind == TokenOther && p.peek().Lex == "*" {
				p.next()
				jt.Args = append(jt.Args, JavaType{Name: "?"})
			} else {
				arg := p.parseKtType()
				if arg.Name != "" {
					jt.Args = append(jt.Args, arg)
				}
			}
			if p.peek().Kind == TokenComma {
				p.next()
			} else if p.peek().Kind != TokenGT {
				p.next()
			}
		}
		if p.peek().Kind == TokenGT {
			p.next()
		}
	}
	// Strip Kotlin nullable '?' suffix
	if p.peek().Kind == TokenOther && p.peek().Lex == "?" {
		p.next()
	}
	return jt
}

func (p *ktParser) readSimpleInitExpr() string {
	var b strings.Builder
	startLine := p.peek().Line
	for p.peek().Kind != TokenEOF && p.peek().Line == startLine && p.peek().Kind != TokenSemi && p.peek().Kind != TokenRBrace {
		t := p.next()
		b.WriteString(t.Lex)
	}
	return strings.TrimSpace(b.String())
}

func (p *ktParser) skipExprUntilCommaOrRParen() {
	depth := 0
	for p.peek().Kind != TokenEOF {
		k := p.peek().Kind
		if k == TokenLParen || k == TokenLBrace || k == TokenLBracket {
			depth++
		} else if k == TokenRParen || k == TokenRBrace || k == TokenRBracket {
			if depth == 0 && k == TokenRParen {
				return
			}
			depth--
		} else if k == TokenComma && depth == 0 {
			return
		}
		p.next()
	}
}

func (p *ktParser) startsType() bool {
	return p.matchIdent("class") || p.matchIdent("object") || p.matchIdent("interface") || p.matchIdent("enum") || p.matchIdent("annotation")
}

func (p *ktParser) skipSingleExprBody() {
	startLine := p.peek().Line
	depth := 0
	for p.peek().Kind != TokenEOF {
		k := p.peek().Kind
		if depth == 0 && p.peek().Line > startLine && (k == TokenAt || k == TokenRBrace || p.matchIdent("fun") || p.matchIdent("val") || p.matchIdent("var") || p.startsType() || p.matchIdent("data") || p.matchIdent("inner")) {
			return
		}
		if k == TokenLParen || k == TokenLBrace || k == TokenLBracket {
			depth++
		} else if k == TokenRParen || k == TokenRBrace || k == TokenRBracket {
			if depth == 0 {
				return
			}
			depth--
		}
		p.next()
	}
}

func (p *ktParser) skipBalanced(openKind, closeKind TokenKind) {
	if p.peek().Kind != openKind {
		return
	}
	depth := 0
	for p.peek().Kind != TokenEOF {
		t := p.next()
		if t.Kind == openKind {
			depth++
		} else if t.Kind == closeKind {
			depth--
			if depth <= 0 {
				return
			}
		}
	}
}
