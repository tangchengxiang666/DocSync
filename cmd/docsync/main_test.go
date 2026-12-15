package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRunCheckDemoExitCodes(t *testing.T) {
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(root, "..", "..")
	src := filepath.Join(root, "examples", "spring-boot-demo", "src", "main", "java")
	spec := filepath.Join(root, "examples", "spring-boot-demo", "openapi.yaml")

	code, err := runCheck(src, spec, "text", "breaking", true, ioDiscard{})
	if err != nil || code != 1 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	code, err = runCheck(src, spec, "json", "none", true, ioDiscard{})
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestInvalidFailOn(t *testing.T) {
	code, err := runCheck("x", "y", "text", "bogus", true, ioDiscard{})
	if err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestInvalidFormat(t *testing.T) {
	code, err := runCheck("x", "y", "xml", "none", true, ioDiscard{})
	if err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestMissingRequiredFlags(t *testing.T) {
	var buf bytes.Buffer
	code, err := runCheck("", "", "text", "none", true, &buf)
	if err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }