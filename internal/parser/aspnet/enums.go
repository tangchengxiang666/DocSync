package aspnet

import (
	"regexp"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

type enumInfo struct {
	values   []string
	asString bool
}

var (
	enumDecl            = regexp.MustCompile(`(?m)((?:\[[^\]]+\]\s*)*)(?:(?:public|private|internal|protected)\s+)?enum\s+(\w+)(?:\s*:\s*[\w.]+)?\s*\{([^{}]*)\}`)
	enumMember          = regexp.MustCompile(`^\s*(?:\[[^\]]+\]\s*)*(\w+)`)
	enumConverter       = regexp.MustCompile(`\bJsonStringEnumConverter\b`)
	globalEnumConverter = regexp.MustCompile(`\.Converters\s*\.\s*Add\s*\(\s*new\s+(?:[\w.]+\.)?JsonStringEnumConverter\s*\(`)
	enumComment         = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`)
)

func (q *bindingIndex) collectEnums(text string) {
	if !strings.Contains(text, "enum") && !strings.Contains(text, "JsonStringEnumConverter") {
		return
	}
	text = enumComment.ReplaceAllString(text, "")
	q.stringEnums = q.stringEnums || globalEnumConverter.MatchString(text)
	for _, m := range enumDecl.FindAllStringSubmatch(text, -1) {
		e := enumInfo{asString: enumConverter.MatchString(m[1])}
		for _, member := range splitTopLevelCommas(m[3]) {
			if v := enumMember.FindStringSubmatch(member); v != nil {
				e.values = append(e.values, v[1])
			}
		}
		q.enums[m[2]] = e
	}
}

// Route/query binding accepts enum names, whereas System.Text.Json uses
// numbers unless an applicable string converter is present.
func (q *bindingIndex) resolveEnums(s *ir.Schema, jsonBody bool, attrs string) {
	if s == nil {
		return
	}
	if s.Type == "array" {
		q.resolveEnums(s.Items, jsonBody, attrs)
		return
	}
	e, ok := q.enums[s.Name]
	if !ok {
		return
	}
	s.Name = ""
	s.Type = "integer"
	if !jsonBody || q.stringEnums || e.asString || enumConverter.MatchString(attrs) {
		s.Type = "string"
		s.Enum = e.values
	}
}

func (q *bindingIndex) wireType(typ string, jsonBody bool, attrs string) *ir.Schema {
	s := csTypeSchema(typ)
	q.resolveEnums(s, jsonBody, attrs)
	return s
}

func (q *bindingIndex) bodySchema(typ string, models map[string]*ir.Schema) *ir.Schema {
	s := q.wireType(typ, true, "")
	inner := s
	for inner != nil && inner.Type == "array" {
		inner = inner.Items
	}
	if inner != nil && inner.Name != "" && models[inner.Name] != nil {
		nullable := inner.Nullable
		*inner = *cloneSch(models[inner.Name])
		inner.Nullable = nullable
	}
	return s
}
