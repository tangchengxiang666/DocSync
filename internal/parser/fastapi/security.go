package fastapi

import (
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func quotedLiteral(v string) string {
	v = strings.TrimSpace(v)
	if len(v) < 2 || v[0] != '"' && v[0] != '\'' || v[len(v)-1] != v[0] || strings.ContainsRune(v[1:len(v)-1], rune(v[0])) {
		return ""
	}
	return v[1 : len(v)-1]
}

func scopeNames(args string) []string {
	raw := keywordValue(args, "scopes")
	if !strings.HasPrefix(raw, "[") || !strings.HasSuffix(raw, "]") {
		return nil
	}
	var names []string
	for _, arg := range splitParamsAware(raw[1 : len(raw)-1]) {
		if n := quotedLiteral(arg); n != "" {
			names = append(names, n)
		}
	}
	return names
}

func scopeDefinitions(raw string) map[string]string {
	scopes := map[string]string{}
	if strings.HasPrefix(raw, "{") && strings.HasSuffix(raw, "}") {
		for _, v := range splitParamsAware(raw[1 : len(raw)-1]) {
			key, desc, ok := cutTopLevel(v, ':')
			if name := quotedLiteral(key); ok && name != "" {
				scopes[name] = quotedLiteral(desc)
			}
		}
	}
	return scopes
}

// Resolve only literal public metadata. Dynamic factories and expressions
// must not become invented OpenAPI credentials or URLs.
func securityScheme(ref, source string) (ir.SecurityRequirement, bool) {
	kind := ref[strings.LastIndexByte(ref, '.')+1:]
	key := ir.SecurityRequirement{ID: kind}
	switch kind {
	case "APIKeyHeader", "APIKeyQuery", "APIKeyCookie", "HTTPBearer", "OAuth2PasswordBearer", "OAuth2AuthorizationCodeBearer", "OAuth2":
	default:
		return key, false
	}
	call, _ := readBalanced(source, 0)
	if len(call) < 2 {
		return key, false
	}
	args := call[1 : len(call)-1]
	key.Optional = keywordValue(args, "auto_error") == "False"
	values := map[string]string{}
	for i, part := range splitParamsAware(args) {
		k, v, ok := cutTopLevel(part, '=')
		if !ok {
			if kind == "OAuth2PasswordBearer" && i == 0 {
				values["tokenUrl"] = quotedLiteral(part)
			}
			if kind == "OAuth2AuthorizationCodeBearer" && i < 2 {
				values[[]string{"authorizationUrl", "tokenUrl"}[i]] = quotedLiteral(part)
			}
			continue
		}
		values[strings.TrimSpace(k)] = quotedLiteral(v)
	}
	if values["scheme_name"] != "" {
		key.ID = values["scheme_name"]
	}
	switch kind {
	case "APIKeyHeader", "APIKeyQuery", "APIKeyCookie":
		key.Definition = ir.SecurityScheme{Type: "apiKey", In: strings.ToLower(strings.TrimPrefix(kind, "APIKey")), Name: values["name"]}
		if values["name"] == "" {
			return key, false
		}
	case "HTTPBearer":
		key.Definition = ir.SecurityScheme{Type: "http", Scheme: "bearer", BearerFormat: values["bearerFormat"]}
	default:
		flows := map[string]ir.OAuthFlow{}
		if kind == "OAuth2" {
			raw := keywordValue(args, "flows")
			if strings.HasPrefix(raw, "{") && strings.HasSuffix(raw, "}") {
				for _, entry := range splitParamsAware(raw[1 : len(raw)-1]) {
					name, v, _ := cutTopLevel(entry, ':')
					name = quotedLiteral(name)
					if name != "authorizationCode" && name != "implicit" && name != "password" && name != "clientCredentials" {
						continue
					}
					v = strings.TrimSpace(v)
					if !strings.HasPrefix(v, "{") || !strings.HasSuffix(v, "}") {
						continue
					}
					f := ir.OAuthFlow{Scopes: map[string]string{}}
					for _, pair := range splitParamsAware(v[1 : len(v)-1]) {
						k, x, _ := cutTopLevel(pair, ':')
						switch quotedLiteral(k) {
						case "tokenUrl":
							f.TokenURL = quotedLiteral(x)
						case "authorizationUrl":
							f.AuthorizationURL = quotedLiteral(x)
						case "refreshUrl":
							f.RefreshURL = quotedLiteral(x)
						case "scopes":
							f.Scopes = scopeDefinitions(strings.TrimSpace(x))
						}
					}
					if name != "implicit" && f.TokenURL == "" || (name == "authorizationCode" || name == "implicit") && f.AuthorizationURL == "" {
						continue
					}
					flows[name] = f
				}
			}
		} else {
			flow := "password"
			if kind == "OAuth2AuthorizationCodeBearer" {
				flow = "authorizationCode"
				if values["authorizationUrl"] == "" {
					return key, false
				}
			}
			if values["tokenUrl"] == "" {
				return key, false
			}
			flows[flow] = ir.OAuthFlow{TokenURL: values["tokenUrl"], AuthorizationURL: values["authorizationUrl"], RefreshURL: values["refreshUrl"], Scopes: scopeDefinitions(keywordValue(args, "scopes"))}
		}
		if len(flows) == 0 {
			return key, false
		}
		key.Definition = ir.SecurityScheme{Type: "oauth2", Flows: flows}
	}
	return key, true
}
