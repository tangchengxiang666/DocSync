package springboot

import "github.com/tangchengxiang666/DocSync/internal/parser/httpstatus"

var builderStatus = map[string]string{"ok": "200", "created": "201", "accepted": "202", "noContent": "204", "badRequest": "400", "notFound": "404", "internalServerError": "500"}

// Use the existing Java/Kotlin lexer so comments, strings and adjacent
// methods cannot supply a status code for this handler.
func responseEntityCodes(tokens []Token) []string {
	var codes []string
	for i, t := range tokens {
		if t.Kind != TokenIdent || t.Lex != "ResponseEntity" || i+3 >= len(tokens) {
			continue
		}
		rest := tokens[i+1:]
		code := ""
		if rest[0].Lex == "." && rest[2].Lex == "(" {
			if rest[1].Lex == "status" {
				code = statusArg(rest[3:])
			} else {
				code = builderStatus[rest[1].Lex]
			}
		} else if rest[0].Kind == TokenLT || rest[0].Kind == TokenLParen {
			// Constructor overloads take the HTTP status as their last argument.
			depth, start := 0, 0
			for j, u := range rest {
				switch u.Kind {
				case TokenLParen:
					depth++
					if depth == 1 {
						start = j + 1
					}
				case TokenComma:
					if depth == 1 {
						start = j + 1
					}
				case TokenRParen:
					depth--
					if depth == 0 {
						code = statusArg(rest[start:j])
					}
				}
				if u.Kind == TokenRParen && depth <= 0 || u.Kind == TokenSemi {
					break
				}
			}
		}
		if code != "" {
			codes = append(codes, code)
		}
	}
	return codes
}

func statusArg(tokens []Token) string {
	for i, t := range tokens {
		if t.Kind == TokenRParen || t.Kind == TokenComma {
			break
		}
		if t.Lex == "HttpStatus" && i+2 < len(tokens) && tokens[i+1].Lex == "." {
			return httpstatus.Resolve(tokens[i+2].Lex)
		}
		if i == 0 && (t.Kind == TokenNumber || t.Kind == TokenIdent) {
			if code := httpstatus.Resolve(t.Lex); code != "" {
				return code
			}
		}
	}
	return ""
}
