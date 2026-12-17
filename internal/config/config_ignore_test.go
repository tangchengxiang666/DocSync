package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadIgnoreFileTabSeparatedEndpoint(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ignore.txt")
	content := "POST\t/api/foo\n*.traceId\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := LoadIgnoreFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.IgnoreEndpoints) != 1 || r.IgnoreEndpoints[0] != "POST\t/api/foo" {
		t.Fatalf("endpoints=%v", r.IgnoreEndpoints)
	}
}

func TestMergeRulesKeepsYAMLRules(t *testing.T) {
	base := Rules{IgnoreFields: []string{"from.yaml"}}
	dir := t.TempDir()
	path := filepath.Join(dir, "ignore.txt")
	if err := os.WriteFile(path, []byte("*.extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := MergeRules(base, path)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.IgnoreFields) != 2 {
		t.Fatalf("fields=%v", out.IgnoreFields)
	}
}