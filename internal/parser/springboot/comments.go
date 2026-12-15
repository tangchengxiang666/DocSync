package springboot

import (
	"strings"
)

// attachComments extracts JavaDoc (/** ... */), leading // comments, and trailing // comments
// and attaches them to FieldDecl.Doc and MethodDecl.Doc.
func attachComments(src string, types []TypeDecl) {
	if len(types) == 0 || src == "" {
		return
	}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for ti := range types {
		for fi := range types[ti].Fields {
			fd := &types[ti].Fields[fi]
			startLine := earliestDeclLine(fd.Line, fd.Anns)
			if doc := extractLeadingComment(lines, startLine); doc != "" {
				fd.Doc = doc
			} else if doc := extractTrailingComment(lines, fd.Line); doc != "" {
				fd.Doc = doc
			}
		}
		for mi := range types[ti].Methods {
			md := &types[ti].Methods[mi]
			startLine := earliestDeclLine(md.Line, md.Anns)
			if doc := extractLeadingComment(lines, startLine); doc != "" {
				md.Doc = doc
			}
		}
	}
}

func earliestDeclLine(declLine int, anns []Annotation) int {
	minLine := declLine
	for _, a := range anns {
		if a.Line > 0 && (minLine == 0 || a.Line < minLine) {
			minLine = a.Line
		}
	}
	return minLine
}

// extractLeadingComment looks immediately above 1-based lineNum for a JavaDoc block or // lines.
func extractLeadingComment(lines []string, lineNum int) string {
	if lineNum <= 1 || lineNum-1 > len(lines) {
		return ""
	}
	idx := lineNum - 2 // 0-based index of line directly above
	for idx >= 0 && strings.TrimSpace(lines[idx]) == "" {
		// Allow at most 1 blank line? No, stop on blank line to avoid picking up unrelated comments.
		return ""
	}
	if idx < 0 {
		return ""
	}
	trimmed := strings.TrimSpace(lines[idx])

	// Case 1: single or multi-line // comment block
	if strings.HasPrefix(trimmed, "//") {
		var parts []string
		for idx >= 0 {
			t := strings.TrimSpace(lines[idx])
			if !strings.HasPrefix(t, "//") {
				break
			}
			txt := strings.TrimSpace(strings.TrimPrefix(t, "//"))
			if txt != "" {
				parts = append([]string{txt}, parts...)
			}
			idx--
		}
		return strings.Join(parts, " ")
	}

	// Case 2: block comment / JavaDoc ending with */
	if strings.HasSuffix(trimmed, "*/") {
		endIdx := idx
		startIdx := -1
		for j := endIdx; j >= 0 && endIdx-j < 40; j-- {
			if strings.Contains(lines[j], "/*") {
				startIdx = j
				break
			}
		}
		if startIdx < 0 {
			return ""
		}
		raw := strings.Join(lines[startIdx:endIdx+1], "\n")
		return cleanJavaDoc(raw)
	}
	return ""
}

// extractTrailingComment extracts a trailing // comment on 1-based lineNum, ignoring // inside strings.
func extractTrailingComment(lines []string, lineNum int) string {
	if lineNum < 1 || lineNum > len(lines) {
		return ""
	}
	line := lines[lineNum-1]
	inDouble, inSingle, escaped := false, false, false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && (inDouble || inSingle) {
			escaped = true
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if !inDouble && !inSingle && ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			return strings.TrimSpace(line[i+2:])
		}
	}
	return ""
}

func cleanJavaDoc(raw string) string {
	// Strip outer /* or /** and */
	if i := strings.Index(raw, "/*"); i >= 0 {
		raw = raw[i+2:]
	}
	if i := strings.LastIndex(raw, "*/"); i >= 0 {
		raw = raw[:i]
	}
	raw = strings.TrimPrefix(raw, "*")
	var out []string
	for _, ln := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(ln)
		s = strings.TrimPrefix(s, "*")
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "@") {
			// Stop at @param / @return / @author tags
			break
		}
		out = append(out, s)
	}
	return strings.TrimSpace(strings.Join(out, " "))
}

// fieldDescription resolves a Java field's description with priority:
// @Schema(description/title) > @ApiModelProperty(value/"") > JavaDoc/line comment.
func fieldDescription(fd FieldDecl) string {
	for _, cand := range []string{
		annotationString(fd.Anns, "Schema", "description"),
		annotationString(fd.Anns, "Schema", "title"),
		annotationString(fd.Anns, "ApiModelProperty", "value"),
		annotationString(fd.Anns, "ApiModelProperty", ""),
		fd.Doc,
	} {
		if s := strings.TrimSpace(cand); s != "" {
			return s
		}
	}
	return ""
}

// methodSummary resolves a Spring controller method's summary with priority:
// @Operation(summary) > @ApiOperation(value/"") > JavaDoc/line comment.
func methodSummary(m MethodDecl) string {
	for _, cand := range []string{
		annotationString(m.Anns, "Operation", "summary"),
		annotationString(m.Anns, "ApiOperation", "value"),
		annotationString(m.Anns, "ApiOperation", ""),
		m.Doc,
	} {
		if s := strings.TrimSpace(cand); s != "" {
			return s
		}
	}
	return ""
}

// paramDescription resolves a method parameter's description with priority:
// @Parameter(description) > @ApiParam(value/"") > @Schema(description).
func paramDescription(anns []Annotation) string {
	for _, cand := range []string{
		annotationString(anns, "Parameter", "description"),
		annotationString(anns, "ApiParam", "value"),
		annotationString(anns, "ApiParam", ""),
		annotationString(anns, "Schema", "description"),
	} {
		if s := strings.TrimSpace(cand); s != "" {
			return s
		}
	}
	return ""
}
