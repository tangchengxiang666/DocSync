package aspnet

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

const jsonNamespace = `(?:(?:global::)?System\.Text\.Json\.Serialization\.)?`

var (
	// Attribute groups belong to the property they immediately precede, even
	// when several properties share the same line.
	jsonProperty = regexp.MustCompile(`((?:\[[^\]]+\]\s*)*)\bpublic\s+(?:(?:required|virtual|override|new|sealed)\s+)*([\w.?\[\]]+(?:\s*<[\w.?\[\]<>,\s]+>\??)?)\s+(\w+)\s*\{\s*get\b`)
	jsonAlias    = regexp.MustCompile(`\b(?:JsonPropertyName|JsonProperty)(?:Attribute)?\s*\(\s*(?:PropertyName\s*=\s*)?"([^"]+)"`)
	jsonIgnore   = regexp.MustCompile(`(?:\[\s*(?:property\s*:)?|,)\s*` + jsonNamespace + `JsonIgnore(?:Attribute)?\s*` +
		`(?:\(\s*(?:Condition\s*=\s*` + jsonNamespace + `JsonIgnoreCondition\.Always\s*)?\)\s*)?[,\]]`)
	quotedCS     = regexp.MustCompile(`@"(?:""|[^"])*"|"(?:\\.|[^"\\])*"`)
	mvcOptions   = regexp.MustCompile(`\.\s*(?:AddJsonOptions|Configure\s*<\s*(?:Microsoft\.AspNetCore\.Mvc\.)?JsonOptions\s*>)\s*\(`)
	namingPolicy = regexp.MustCompile(`\bJsonSerializerOptions\s*\.\s*PropertyNamingPolicy\s*=\s*(null|(?:System\.Text\.Json\.)?JsonNamingPolicy\s*\.\s*CamelCase)\s*(?:;|}|$)`)
)

// Conditional ignores (WhenWritingNull/Default) still allow the field on
// the wire. Only unconditional ignores remove it from both JSON schemas.
func ignoredJSONProperty(attrs string) bool {
	return strings.Contains(attrs, "JsonIgnore") && jsonIgnore.MatchString(quotedCS.ReplaceAllString(attrs, `""`))
}

// The web default belongs to MVC's JSON formatter. A serializer created for
// an unrelated operation must not change the contract of every controller.
func (q *bindingIndex) collectJSONOptions(text string) bool {
	if !strings.Contains(text, "PropertyNamingPolicy") {
		return false
	}
	code := quotedCS.ReplaceAllString(text, `""`)
	found := false
	for _, loc := range mvcOptions.FindAllStringIndex(code, -1) {
		args, ok := parameterList(code[loc[1]-1:])
		if !ok {
			continue
		}
		for _, m := range namingPolicy.FindAllStringSubmatch(args, -1) {
			q.keepJSONNames = m[1] == "null"
			found = true
		}
	}
	return found
}

// Match System.Text.Json's leading-capital run, including URLValue -> urlValue
// and UserID -> userID. A JSON alias is already a wire name.
func (q *bindingIndex) jsonName(name, attrs string) string {
	if m := jsonAlias.FindStringSubmatch(attrs); m != nil {
		return m[1]
	}
	if q.keepJSONNames || name == "" {
		return name
	}
	runes := []rune(name)
	for i, r := range runes {
		if !unicode.IsUpper(r) || (i > 0 && i+1 < len(runes) && !unicode.IsUpper(runes[i+1])) {
			break
		}
		runes[i] = unicode.ToLower(r)
	}
	return string(runes)
}

// Model names can refer to declarations in later files. Resolve after the
// source pass, without sharing mutable field flags between different uses.
func expandJSON(root *ir.Schema, models map[string]*ir.Schema) *ir.Schema {
	active := map[string]bool{}
	budget := 8192
	var expand func(*ir.Schema, int) *ir.Schema
	expand = func(s *ir.Schema, depth int) *ir.Schema {
		if s == nil {
			return nil
		}
		out := *s
		if depth >= 64 || budget <= 0 {
			return &ir.Schema{Type: "any", Required: s.Required}
		}
		budget--
		switch {
		case s.Items != nil:
			out.Items = expand(s.Items, depth+1)
		case s.AdditionalProperties != nil:
			out.AdditionalProperties = expand(s.AdditionalProperties, depth+1)
		case s.Type == "object" && models[s.Name] != nil && !active[s.Name]:
			active[s.Name] = true
			out.Properties = map[string]*ir.Schema{}
			// Keep the same fields on every run if a deep graph hits the budget.
			props := models[s.Name].Properties
			for _, name := range slices.Sorted(maps.Keys(props)) {
				out.Properties[name] = expand(props[name], depth+1)
			}
			delete(active, s.Name)
		}
		return &out
	}
	return expand(root, 0)
}
