package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSpecHeadersEmptyKeyRejected(t *testing.T) {
	_, err := ParseSpecHeaders([]string{":value"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestResolveInputFilesAndUnmatchedFile(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "com", "demo")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	ctrl := filepath.Join(sub, "TaskController.java")
	if err := os.WriteFile(ctrl, []byte(`
package com.demo;
import org.springframework.web.bind.annotation.*;
@RestController
@RequestMapping("/tasks")
public class TaskController {
    @GetMapping("/{id}")
    public String get(@PathVariable String id) { return id; }
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	emptyFile := filepath.Join(dir, "README.txt")
	if err := os.WriteFile(emptyFile, []byte("not a controller"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Relative to --src should succeed
	c, _, err := ParseCode(ScanOptions{
		Src:   dir,
		Lang:  "spring-boot",
		Files: []string{"com/demo/TaskController.java"},
	})
	if err != nil {
		t.Fatalf("expected relative --file to succeed, got %v", err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("expected 1 endpoint, got %d", len(c.Endpoints))
	}

	// Missing file should fail
	if _, _, err := ParseCode(ScanOptions{
		Src:   dir,
		Lang:  "spring-boot",
		Files: []string{"NonExistent.java"},
	}); err == nil {
		t.Fatal("expected error for missing --file")
	}

	// Existing directory should report "is a directory"
	if _, _, err := ParseCode(ScanOptions{
		Src:   dir,
		Lang:  "spring-boot",
		Files: []string{sub},
	}); err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Fatalf("expected 'is a directory' error for directory --file, got %v", err)
	}

	// Existing file matching 0 endpoints should fail
	if _, _, err := ParseCode(ScanOptions{
		Src:   dir,
		Lang:  "spring-boot",
		Files: []string{emptyFile},
	}); err == nil {
		t.Fatal("expected error when --file matches 0 endpoints")
	}
}
