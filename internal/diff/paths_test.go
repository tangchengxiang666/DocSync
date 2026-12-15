package diff

import (
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestNormalizeHTTPPath(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", "/"},
		{"foo", "/foo"},
		{"/foo//bar/", "/foo/bar"},
		{"/", "/"},
	}
	for _, tc := range tests {
		if got := ir.NormalizeHTTPPath(tc.in); got != tc.want {
			t.Fatalf("%q => %q want %q", tc.in, got, tc.want)
		}
	}
}

func TestTemplatePath(t *testing.T) {
	if got := TemplatePath("/social/report/{id}"); got != "/social/report/{}" {
		t.Fatalf("got %s", got)
	}
}