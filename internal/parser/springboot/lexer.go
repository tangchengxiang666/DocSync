package springboot

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type TokenKind int

const (
	TokenEOF TokenKind = iota
	TokenIdent
	TokenAt
	TokenString
	TokenNumber
	TokenLBrace
	TokenRBrace
	TokenLParen
	TokenRParen
	TokenLBracket
	TokenRBracket
	TokenLT
	TokenGT
	TokenComma
	TokenSemi
	TokenColon
	TokenEq
	TokenDot
	TokenOther
)

type Token struct {
	Kind TokenKind
	Lex  string
	Line int
}

type Lexer struct {
	src  string
	pos  int
	line int
}

func NewLexer(src string) *Lexer {
	return &Lexer{src: src, line: 1}
}

func (l *Lexer) Next() Token {
	l.skipSpaceAndComments()
	if l.pos >= len(l.src) {
		return Token{Kind: TokenEOF, Line: l.line}
	}
	line := l.line
	if l.peekTextBlock() {
		s, _ := l.readTextBlock()
		return Token{Kind: TokenString, Lex: s, Line: line}
	}
	ch := l.src[l.pos]

	switch ch {
	case '@':
		l.pos++
		name := l.readIdent()
		return Token{Kind: TokenAt, Lex: "@" + name, Line: line}
	case '"':
		s, _ := l.readString('"')
		return Token{Kind: TokenString, Lex: s, Line: line}
	case '\'':
		s, _ := l.readCharLiteral()
		return Token{Kind: TokenString, Lex: s, Line: line}
	case '{':
		l.pos++
		return Token{Kind: TokenLBrace, Lex: "{", Line: line}
	case '}':
		l.pos++
		return Token{Kind: TokenRBrace, Lex: "}", Line: line}
	case '(':
		l.pos++
		return Token{Kind: TokenLParen, Lex: "(", Line: line}
	case ')':
		l.pos++
		return Token{Kind: TokenRParen, Lex: ")", Line: line}
	case '[':
		l.pos++
		return Token{Kind: TokenLBracket, Lex: "[", Line: line}
	case ']':
		l.pos++
		return Token{Kind: TokenRBracket, Lex: "]", Line: line}
	case '<':
		l.pos++
		return Token{Kind: TokenLT, Lex: "<", Line: line}
	case '>':
		l.pos++
		return Token{Kind: TokenGT, Lex: ">", Line: line}
	case ',':
		l.pos++
		return Token{Kind: TokenComma, Lex: ",", Line: line}
	case ';':
		l.pos++
		return Token{Kind: TokenSemi, Lex: ";", Line: line}
	case ':':
		l.pos++
		return Token{Kind: TokenColon, Lex: ":", Line: line}
	case '=':
		l.pos++
		return Token{Kind: TokenEq, Lex: "=", Line: line}
	case '.':
		if l.pos+2 < len(l.src) && l.src[l.pos:l.pos+3] == "..." {
			l.pos += 3
			return Token{Kind: TokenOther, Lex: "...", Line: line}
		}
		l.pos++
		return Token{Kind: TokenDot, Lex: ".", Line: line}
	}

	if unicode.IsDigit(rune(ch)) {
		lex := l.readNumber()
		return Token{Kind: TokenNumber, Lex: lex, Line: line}
	}

	if unicode.IsLetter(rune(ch)) || ch == '_' || ch == '$' {
		lex := l.readIdent()
		return Token{Kind: TokenIdent, Lex: lex, Line: line}
	}

	l.pos++
	return Token{Kind: TokenOther, Lex: string(ch), Line: line}
}

func (l *Lexer) peekTextBlock() bool {
	return l.pos+2 < len(l.src) && l.src[l.pos:l.pos+3] == `"""`
}

func (l *Lexer) skipSpaceAndComments() {
	for l.pos < len(l.src) {
		if l.pos+1 < len(l.src) && l.src[l.pos:l.pos+2] == "//" {
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.pos++
			}
			continue
		}
		if l.pos+1 < len(l.src) && l.src[l.pos:l.pos+2] == "/*" {
			l.pos += 2
			for l.pos < len(l.src) {
				if l.pos+1 < len(l.src) && l.src[l.pos:l.pos+2] == "*/" {
					l.pos += 2
					break
				}
				if l.src[l.pos] == '\n' {
					l.line++
				}
				l.pos++
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(l.src[l.pos:])
		if unicode.IsSpace(r) {
			if r == '\n' {
				l.line++
			}
			l.pos += size
			continue
		}
		break
	}
}

func (l *Lexer) readTextBlock() (string, bool) {
	l.pos += 3
	var b strings.Builder
	for l.pos < len(l.src) {
		if l.pos+2 < len(l.src) && l.src[l.pos:l.pos+3] == `"""` {
			l.pos += 3
			return b.String(), true
		}
		if l.src[l.pos] == '\\' && l.pos+1 < len(l.src) {
			l.pos++
			switch l.src[l.pos] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case '"':
				b.WriteByte('"')
			default:
				b.WriteByte(l.src[l.pos])
			}
			l.pos++
			continue
		}
		if l.src[l.pos] == '\n' {
			l.line++
		}
		b.WriteByte(l.src[l.pos])
		l.pos++
	}
	return b.String(), false
}

func (l *Lexer) readCharLiteral() (string, bool) {
	l.pos++
	var b strings.Builder
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == '\\' && l.pos+1 < len(l.src) {
			l.pos += 2
			esc := l.src[l.pos-1]
			switch esc {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '\'', '"', '\\', '/':
				b.WriteByte(esc)
			default:
				b.WriteByte(esc)
			}
			continue
		}
		if ch == '\'' {
			l.pos++
			return b.String(), true
		}
		if ch == '\n' {
			l.line++
		}
		b.WriteByte(ch)
		l.pos++
	}
	return b.String(), false
}

func (l *Lexer) readIdent() string {
	start := l.pos
	for l.pos < len(l.src) {
		r, size := utf8.DecodeRuneInString(l.src[l.pos:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$' {
			l.pos += size
			continue
		}
		break
	}
	return l.src[start:l.pos]
}

func (l *Lexer) readNumber() string {
	start := l.pos
	for l.pos < len(l.src) {
		r, size := utf8.DecodeRuneInString(l.src[l.pos:])
		if unicode.IsDigit(r) || r == '.' || r == 'e' || r == 'E' || r == '-' || r == '+' {
			l.pos += size
			continue
		}
		break
	}
	return l.src[start:l.pos]
}

func (l *Lexer) readString(quote byte) (string, bool) {
	l.pos++
	var b strings.Builder
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == '\\' && l.pos+1 < len(l.src) {
			l.pos += 2
			esc := l.src[l.pos-1]
			switch esc {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '"', '\\', '/':
				b.WriteByte(esc)
			default:
				b.WriteByte(esc)
			}
			continue
		}
		if ch == quote {
			l.pos++
			return b.String(), true
		}
		if ch == '\n' {
			l.line++
		}
		b.WriteByte(ch)
		l.pos++
	}
	return b.String(), false
}