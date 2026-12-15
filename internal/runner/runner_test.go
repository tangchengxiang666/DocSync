package runner

import (
	"testing"
)

func TestParseSpecHeadersEmptyKeyRejected(t *testing.T) {
	_, err := ParseSpecHeaders([]string{":value"})
	if err == nil {
		t.Fatal("expected error")
	}
}