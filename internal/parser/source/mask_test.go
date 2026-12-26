package source

import (
	"strings"
	"testing"
)

func TestMaskKeepsLiteralsAndLocations(t *testing.T) {
	for _, tc := range []struct {
		mask         func(string) string
		src, literal string
	}{
		{Python, "x = '#tag' # hidden\r\n\"\"\"中文\nhidden\"\"\"\ncode()", "'#tag'"},
		{CSharp, "var url = @\"https://api\"; // hidden\r\n/*中文\nhidden*/ code()", `@"https://api"`},
	} {
		out := tc.mask(tc.src)
		if strings.Contains(out, "hidden") || !strings.Contains(out, tc.literal) ||
			strings.Index(out, "code()") != strings.Index(tc.src, "code()") ||
			strings.Count(out, "\n") != strings.Count(tc.src, "\n") {
			t.Errorf("got %q from %q", out, tc.src)
		}
	}
}
