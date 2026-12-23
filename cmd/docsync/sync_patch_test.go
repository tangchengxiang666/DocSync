package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPatchSyncResolvePlatformAutoSpec(t *testing.T) {
	p := patchSyncOpts{auto: true}
	got, err := p.resolvePlatform(sourceFlags{spec: "./openapi.yaml"})
	if err != nil || got != "spec" {
		t.Fatalf("got %q err=%v", got, err)
	}
}

func TestPatchSyncRunPlatformSpecDryRunSkipsWrite(t *testing.T) {
	dir := t.TempDir()
	specPath := filepath.Join(dir, "openapi.yaml")
	before := []byte("openapi: 3.0.3\npaths: {}\n")
	if err := os.WriteFile(specPath, before, 0644); err != nil {
		t.Fatal(err)
	}
	sf := sourceFlags{spec: specPath}
	err := runPlatformSync(context.Background(), "spec", sf, []byte(`{"openapi":"3.0.3","paths":{"/x":{"get":{"responses":{"200":{"description":"ok"}}}}}}`), 0, "", "", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("dry-run modified spec: %s", after)
	}
}

func TestPatchSyncValidateExclusive(t *testing.T) {
	p := patchSyncOpts{postman: true, yapi: true}
	if err := p.validate(); err == nil || !strings.Contains(err.Error(), "only one") {
		t.Fatalf("expected exclusive sync error, got %v", err)
	}
}