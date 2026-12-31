// Package source keeps line numbers and byte offsets stable while hiding
// non-executable text from the framework-specific source scanners.
package source

import "regexp"

const quoted = `"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'`

var (
	pythonTokens   = regexp.MustCompile(quotedTriple + `|` + quoted)
	pythonLiterals = regexp.MustCompile(`(` + quoted + `)`)
	csharpTokens   = regexp.MustCompile(`(//[^\n]*|(?s:/\*.*?\*/))|@"(?:""|[^"])*"|` + quoted)
)

const quotedTriple = `(#[^\n]*|(?s:""".*?"""|'''.*?'''))`

// Python masks comments and triple-quoted examples. Ordinary quoted literals
// remain available for paths, field names and regular expressions.
func Python(src string) string { return mask(src, pythonTokens) }

// PythonCode also hides ordinary literals after Python has removed comments.
func PythonCode(src string) string { return mask(src, pythonLiterals) }

func CSharp(src string) string { return mask(src, csharpTokens) }

func mask(src string, tokens *regexp.Regexp) string {
	var dst []byte
	for _, m := range tokens.FindAllStringSubmatchIndex(src, -1) {
		if m[2] < 0 {
			continue
		}
		if dst == nil {
			dst = []byte(src)
		}
		for i := m[2]; i < m[3]; i++ {
			if dst[i] != '\n' && dst[i] != '\r' {
				dst[i] = ' '
			}
		}
	}
	if dst == nil {
		return src
	}
	return string(dst)
}
