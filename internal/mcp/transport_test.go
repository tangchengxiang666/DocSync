package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

type shortWriter struct{}

func (shortWriter) Write(b []byte) (int, error) { return len(b) - 1, nil }

func TestServePropagatesResponseFailures(t *testing.T) {
	for _, msg := range []string{`{"id":1,"method":"ping"}`, `{`, `null`, `{}`} {
		err := NewServer().Serve(strings.NewReader(msg), shortWriter{})
		if !errors.Is(err, io.ErrShortWrite) {
			t.Errorf("short write for %s: %v", msg, err)
		}
	}
	if err := writeResponse(io.Discard, nil, make(chan int), nil); err == nil {
		t.Fatal("ignored marshal error")
	}
}

func TestServeRecoversFromInvalidFrames(t *testing.T) {
	var out bytes.Buffer
	err := NewServer().Serve(strings.NewReader("\n{\n{}\n[]\n"+`{"id":7,"method":"ping"}`), &out)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for _, code := range []int{-32700, -32600, -32600, 0} {
		var resp jsonRPCResponse
		if err := dec.Decode(&resp); err != nil {
			t.Fatal(err)
		}
		if code == 0 {
			if resp.Error != nil || string(resp.ID) != "7" {
				t.Fatalf("last frame not processed: %+v", resp)
			}
		} else if resp.Error == nil || resp.Error.Code != code {
			t.Fatalf("expected %d, got %+v", code, resp)
		}
	}
}

func TestReadStopsAtMessageLimit(t *testing.T) {
	// A bounded local reader simulates a long frame without a terminator.
	in := bytes.NewReader(make([]byte, maxMessageSize+8192))
	_, err := readMessage(bufio.NewReaderSize(in, 4096))
	if err == nil || !strings.Contains(err.Error(), "exceeds") || in.Len() == 0 {
		t.Fatalf("err=%v remaining=%d", err, in.Len())
	}
}
