package progress

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestProgressBarDisabledNoOutput(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 3, false)
	b.Step(1, "scanning")
	b.Step(2, "loading")
	b.Done()
	b.Done() // idempotent
	if buf.Len() != 0 {
		t.Fatalf("expected no output when disabled, got %q", buf.String())
	}
}

func TestProgressBarEnabledRendersAndClears(t *testing.T) {
	var buf bytes.Buffer
	b := New(&buf, 3, true)
	b.Step(1, "Scanning source...")
	time.Sleep(120 * time.Millisecond)
	b.Step(3, "Comparing...")
	time.Sleep(100 * time.Millisecond)
	b.Done()
	out := buf.String()
	if !strings.Contains(out, "1/3") && !strings.Contains(out, "3/3") {
		t.Fatalf("expected progress ratio in output, got %q", out)
	}
	if !strings.HasSuffix(out, "\r\033[K") {
		t.Fatalf("expected clear sequence at end, got %q", out)
	}
}
