package fastapi

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/tangchengxiang666/DocSync/internal/parser/affected"
	"github.com/tangchengxiang666/DocSync/internal/parser/pymounts"
)

type modelMode int

const (
	inputModel modelMode = iota
	outputModel
)

type aliasGenerator struct {
	alias, validation, serialization string
}

var (
	configCall   = regexp.MustCompile(`(?m)^[ \t]+model_config\s*(?::\s*[\w.]+\s*)?=\s*(?:(?:pydantic\.)?ConfigDict|dict)\s*\(`)
	configMember = regexp.MustCompile(`(?m)^[ \t]+alias_generator\s*=\s*([.\w]+)`)
	configDict   = regexp.MustCompile(`(?m)^[ \t]+model_config\s*=\s*\{[^}]*?["']alias_generator["']\s*:\s*([\w.]+)`)
	alreadyCamel = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)
	digitLower   = regexp.MustCompile(`[0-9][a-z]`)
)

// Only evaluate known Pydantic generators. An explicit None or an unknown
// callable disables inheritance without executing application code.
func readGenerator(body, bases string, imports pymounts.Imports) *aliasGenerator {
	value := keywordValue(bases, "alias_generator")
	if loc := configCall.FindStringIndex(body); loc != nil {
		if call, _ := readBalanced(body, loc[1]-1); len(call) >= 2 && strings.HasSuffix(call, ")") {
			value = keywordValue(call[1:len(call)-1], "alias_generator")
		}
	} else if m := configDict.FindStringSubmatch(body); m != nil {
		value = m[1]
	} else if strings.Contains(body, "class Config:") {
		if m := configMember.FindStringSubmatch(body); m != nil {
			value = m[1]
		}
	}
	if value == "" {
		return nil
	}
	generator := func(name string) string {
		return strings.TrimPrefix(imports.Expand(name), "pydantic.alias_generators.")
	}
	if head, args, ok := strings.Cut(value, "("); ok && (head == "AliasGenerator" || head == "pydantic.AliasGenerator") && strings.HasSuffix(args, ")") {
		args = strings.TrimSuffix(args, ")")
		return &aliasGenerator{generator(keywordValue(args, "alias")), generator(keywordValue(args, "validation_alias")), generator(keywordValue(args, "serialization_alias"))}
	}
	return &aliasGenerator{alias: generator(value)}
}

func generatedName(kind, name string) string {
	switch kind {
	case "to_camel", "to_pascal":
		if kind == "to_camel" && alreadyCamel.MatchString(name) && !digitLower.MatchString(name) {
			return name
		}
		chars := []rune(name)
		var b strings.Builder
		first := true
		for i, c := range chars {
			if c == '_' && i > 0 && i+1 < len(chars) && chars[i-1] != '_' && chars[i+1] != '_' {
				continue
			}
			if unicode.IsLetter(c) {
				if (i == 0 || !unicode.IsLetter(chars[i-1])) && !(first && kind == "to_camel") {
					c = unicode.ToUpper(c)
				} else {
					c = unicode.ToLower(c)
				}
			}
			if c != '_' {
				first = false
			}
			b.WriteRune(c)
		}
		return b.String()
	case "to_snake":
		var b strings.Builder
		chars := []rune(name)
		for i, c := range chars {
			if i > 0 {
				prev := chars[i-1]
				acronym := unicode.IsUpper(prev) && i+1 < len(chars) && unicode.IsLower(chars[i+1])
				if (unicode.IsUpper(c) && (acronym || unicode.IsLower(prev) || unicode.IsDigit(prev))) || unicode.IsDigit(c) && unicode.IsLower(prev) {
					b.WriteByte('_')
				}
			}
			b.WriteRune(unicode.ToLower(c))
		}
		return b.String()
	}
	return ""
}

func (f *pyField) readMetadata(useDefault bool) {
	head, rest, ok := strings.Cut(f.typ, "[")
	if !ok || !strings.HasSuffix(rest, "]") || (head != "Annotated" && head != "typing.Annotated" && head != "typing_extensions.Annotated") {
		return
	}
	_, meta, _ := cutTopLevel(rest[:len(rest)-1], ',')
	for _, part := range splitParamsAware(meta) {
		if loc := fieldCall.FindStringIndex(part); loc != nil {
			if args, _ := readBalanced(part, loc[1]-1); len(args) >= 2 && strings.HasSuffix(args, ")") {
				f.readField(args[1:len(args)-1], useDefault)
			}
		}
	}
}

func (f *pyField) readField(args string, useDefault bool) {
	if useDefault {
		f.required = isPydanticFieldRequired(args)
	}
	for i, arg := range splitParamsAware(args) {
		key, value, named := cutTopLevel(arg, '=')
		if !named {
			if i == 0 && useDefault {
				f.defaultValue = literalDefault(arg)
			}
			continue
		}
		switch strings.TrimSpace(key) {
		case "alias":
			f.alias = quotedLiteral(value)
		case "validation_alias":
			f.validation = quotedLiteral(value)
		case "serialization_alias":
			f.serialization = quotedLiteral(value)
		case "alias_priority":
			f.preferGenerator = strings.TrimSpace(value) == "1"
		case "exclude":
			f.excluded = strings.TrimSpace(value) == "True"
		case "default":
			if useDefault {
				f.defaultValue = literalDefault(value)
			}
		}
	}
}

func literalDefault(v string) any {
	v = strings.TrimSpace(v)
	switch v {
	case "", "...", "None":
		return nil
	case "False", "True":
		return v == "True"
	case `""`, "''":
		return ""
	}
	if s := quotedLiteral(v); s != "" {
		return s
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		return n
	}
	if n, err := strconv.ParseFloat(v, 64); err == nil && strings.ContainsAny(v, "0123456789") {
		return n
	}
	return nil
}

func (f *pyField) resolveNames(g *aliasGenerator) {
	if g != nil {
		common := generatedName(g.alias, f.name)
		input := cmp.Or(generatedName(g.validation, f.name), common)
		output := cmp.Or(generatedName(g.serialization, f.name), common)
		if f.preferGenerator {
			f.alias = cmp.Or(common, f.alias)
			f.validation = cmp.Or(input, f.validation)
			f.serialization = cmp.Or(output, f.serialization)
		}
		f.validation = cmp.Or(f.validation, f.alias, input)
		f.serialization = cmp.Or(f.serialization, f.alias, output)
		f.alias = cmp.Or(f.alias, common)
	}
	f.validation = cmp.Or(f.validation, f.alias, f.name)
	f.serialization = cmp.Or(f.serialization, f.alias, f.name)
}

// Merge by Python name before applying the derived class's generator. This
// avoids retaining an inherited wire key when a subclass overrides the field.
func prepareModels(idx map[string]*pyClass) {
	done := map[string]bool{}
	var inherit func(*pyClass, int)
	inherit = func(pc *pyClass, depth int) {
		if pc == nil || done[pc.name] || depth >= maxDepth {
			return
		}
		done[pc.name] = true
		var fields []pyField
		seen := map[string]bool{}
		add := func(src []pyField) {
			for _, f := range src {
				if !seen[f.name] {
					seen[f.name] = true
					fields = append(fields, f)
				}
			}
		}
		add(pc.fields)
		for _, base := range pc.bases {
			if parent := idx[base]; parent != nil {
				inherit(parent, depth+1)
				add(parent.fields)
				if pc.generator == nil {
					pc.generator = parent.generator
				}
			}
		}
		pc.fields = fields
	}
	for _, pc := range idx {
		inherit(pc, 0)
	}
	split := map[string]bool{}
	for _, pc := range idx {
		for i := range pc.fields {
			f := &pc.fields[i]
			f.resolveNames(pc.generator)
			if f.computed || f.excluded || f.validation != f.serialization {
				split[pc.name] = true
			}
		}
	}
	// The exporter interns components by name. Parents of a model with
	// distinct input/output keys also need separate references.
	if len(split) > 0 {
		for name := range affected.Propagate(split, modelDependents(idx)) {
			idx[name].split = true
		}
	}
}
