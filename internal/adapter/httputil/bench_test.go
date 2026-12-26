package httputil

import (
	"strings"
	"testing"
)

func BenchmarkRedactSecrets(b *testing.B) {
	for _, tc := range []struct {
		name, msg string
	}{
		{"plain", "GET /example: connection closed"},
		{"repeated", strings.Repeat("GET /example?token=test&api_key=fixture ", 100)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				RedactSecrets(tc.msg)
			}
		})
	}
}
