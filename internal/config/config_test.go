package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRelativePaths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".docsyncrc.yaml")
	content := "parser: gin\nsrc: ./code\nspec: ../openapi.yaml\nformat: json\nfail_on: none\n"
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cfg.Src, "code") {
		t.Fatalf("src=%q", cfg.Src)
	}
}

func TestDiscover(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "nested")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, ".docsyncrc.yml")
	if err := os.WriteFile(want, []byte("parser: auto\n"), 0644); err != nil {
		t.Fatal(err)
	}
	got, err := Discover(sub)
	if err != nil || got != want {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestYApiMergeAndTokenFieldHint(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "y.yaml")
	_ = os.WriteFile(p, []byte("yapi_merge: broken\n"), 0644)
	if _, err := Load(p); err == nil {
		t.Fatal("yapi_merge")
	}
	_ = os.WriteFile(p, []byte("yapi_token: secret\n"), 0644)
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "APIFOX_ACCESS_TOKEN") {
		t.Fatalf("token hint: %v", err)
	}
}

func TestInvalidValues(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bad.yaml")
	_ = os.WriteFile(p, []byte("parser: not-a-parser\n"), 0644)
	if _, err := Load(p); err == nil {
		t.Fatal("parser")
	}
	_ = os.WriteFile(p, []byte("parser: django\n"), 0644)
	if _, err := Load(p); err != nil {
		t.Fatalf("django parser should be valid: %v", err)
	}
	_ = os.WriteFile(p, []byte("fail_on: always\n"), 0644)
	if _, err := Load(p); err == nil {
		t.Fatal("fail_on")
	}
	_ = os.WriteFile(p, []byte("rules:\n  severity_overrides:\n    bogus: ignore\n"), 0644)
	if _, err := Load(p); err == nil {
		t.Fatal("override key")
	}
}