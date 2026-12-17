package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiffDirModeNoDrift(t *testing.T) {
	src := filepath.Join("..", "..", "examples", "spring-boot-demo", "src", "main", "java")
	if _, err := os.Stat(src); err != nil {
		t.Skip(src)
	}
	var buf bytes.Buffer
	code, err := runDiff(diffRunOpts{
		sf:     sourceFlags{src: src},
		co:     checkOpts{lang: "spring-boot"},
		format: "text", failOn: "none",
		baseDir: src, headDir: src,
	}, &buf)
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%s", code, err, buf.String())
	}
	if !strings.Contains(buf.String(), "0") {
		t.Fatalf("unexpected output: %s", buf.String())
	}
}

func TestDiffGitMissingBaseSubdirAutoLang(t *testing.T) {
	dir := initDiffTestRepo(t)
	mod := filepath.Join(dir, "module", "src", "DemoController.java")
	if err := os.MkdirAll(filepath.Dir(mod), 0o755); err != nil {
		t.Fatal(err)
	}
	java := `@RestController
class DemoController {
  @GetMapping("/demo")
  public String demo() { return "ok"; }
}
`
	if err := os.WriteFile(mod, []byte(java), 0o644); err != nil {
		t.Fatal(err)
	}
	runDiffGit(t, dir, "add", "module")
	runDiffGit(t, dir, "commit", "-m", "module")
	var buf bytes.Buffer
	code, err := runDiff(diffRunOpts{
		sf: sourceFlags{src: filepath.Join(dir, "module", "src")},
		co: checkOpts{lang: "auto"},
		format: "json", failOn: "none",
		baseRef: "HEAD~1", headRef: "WORKTREE",
	}, &buf)
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%s", code, err, buf.String())
	}
}

func TestDiffGitSingleFileAddedInWorktree(t *testing.T) {
	dir := initDiffTestRepo(t)
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(srcDir, "ExistingController.java")
	existingCode := `@RestController
class ExistingController {
  @GetMapping("/existing")
  public String existing() { return "ok"; }
}
`
	if err := os.WriteFile(existing, []byte(existingCode), 0o644); err != nil {
		t.Fatal(err)
	}
	runDiffGit(t, dir, "add", "src")
	runDiffGit(t, dir, "commit", "-m", "add existing")

	added := filepath.Join(srcDir, "NewController.java")
	addedCode := `@RestController
class NewController {
  @PostMapping("/created")
  public String created() { return "ok"; }
}
`
	if err := os.WriteFile(added, []byte(addedCode), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	code, err := runDiff(diffRunOpts{
		sf:     sourceFlags{src: srcDir, files: []string{added}},
		co:     checkOpts{lang: "auto"},
		format: "json", failOn: "breaking",
		baseRef: "HEAD", headRef: "WORKTREE",
	}, &buf)
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%s", code, err, buf.String())
	}
	out := buf.String()
	if !strings.Contains(out, "/created") || strings.Contains(out, "/existing") {
		t.Fatalf("expected only /created endpoint in diff report, got: %s", out)
	}
}

func TestDiffGitSingleFileDeletedInWorktree(t *testing.T) {
	dir := initDiffTestRepo(t)
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(srcDir, "KeepController.java")
	keepCode := `@RestController
class KeepController {
  @GetMapping("/keep")
  public String keep() { return "ok"; }
}
`
	deleted := filepath.Join(srcDir, "LegacyController.java")
	legacyCode := `@RestController
class LegacyController {
  @DeleteMapping("/legacy")
  public String legacy() { return "ok"; }
}
`
	if err := os.WriteFile(existing, []byte(keepCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(deleted, []byte(legacyCode), 0o644); err != nil {
		t.Fatal(err)
	}
	runDiffGit(t, dir, "add", "src")
	runDiffGit(t, dir, "commit", "-m", "add controllers")

	if err := os.Remove(deleted); err != nil {
		t.Fatal(err)
	}

	for _, fileArg := range []string{"LegacyController.java", deleted} {
		var buf bytes.Buffer
		code, err := runDiff(diffRunOpts{
			sf:     sourceFlags{src: srcDir, files: []string{fileArg}},
			co:     checkOpts{lang: "auto"},
			format: "json", failOn: "breaking",
			baseRef: "HEAD", headRef: "WORKTREE",
		}, &buf)
		if err != nil {
			t.Fatalf("fileArg=%q err=%v out=%s", fileArg, err, buf.String())
		}
		if code != 1 {
			t.Fatalf("fileArg=%q expected breaking exit code 1, got %d out=%s", fileArg, code, buf.String())
		}
		out := buf.String()
		if !strings.Contains(out, "/legacy") || strings.Contains(out, "/keep") {
			t.Fatalf("fileArg=%q expected only /legacy in report, got: %s", fileArg, out)
		}
	}
}

func TestDiffGitSingleFileMissingInBothRevsFails(t *testing.T) {
	dir := initDiffTestRepo(t)
	srcDir := filepath.Join(dir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(srcDir, "KeepController.java")
	keepCode := `@RestController
class KeepController {
  @GetMapping("/keep")
  public String keep() { return "ok"; }
}
`
	if err := os.WriteFile(existing, []byte(keepCode), 0o644); err != nil {
		t.Fatal(err)
	}
	runDiffGit(t, dir, "add", "src")
	runDiffGit(t, dir, "commit", "-m", "add keep")

	var buf bytes.Buffer
	code, err := runDiff(diffRunOpts{
		sf:     sourceFlags{src: srcDir, files: []string{"NotExistController.java"}},
		co:     checkOpts{lang: "auto"},
		format: "json", failOn: "none",
		baseRef: "HEAD", headRef: "WORKTREE",
	}, &buf)
	if err == nil || code != 2 {
		t.Fatalf("expected error and code 2, got code=%d err=%v", code, err)
	}
	if !strings.Contains(err.Error(), "not found in either revision") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func initDiffTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runDiffGit(t, dir, "init")
	runDiffGit(t, dir, "config", "user.email", "t@t.com")
	runDiffGit(t, dir, "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("init"), 0o644); err != nil {
		t.Fatal(err)
	}
	runDiffGit(t, dir, "add", "README.md")
	runDiffGit(t, dir, "commit", "-m", "init")
	return dir
}

func runDiffGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s %v", args, out, err)
	}
}

func TestDiffNonGitRefModeFails(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	defer os.Chdir(old)
	_ = os.Chdir(dir)
	code, err := runDiff(diffRunOpts{
		co: checkOpts{}, format: "text", failOn: "none",
		baseRef: "main",
	}, &bytes.Buffer{})
	if err == nil && code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestExportSpringDemo(t *testing.T) {
	root := filepath.Join("..", "..", "examples", "idea-showcase-demo", "src", "main", "java")
	ctl := filepath.Join(root, "com", "docsync", "demo", "order", "controller", "OrderController.java")
	if _, err := os.Stat(ctl); err != nil {
		t.Skip(ctl)
	}
	var buf bytes.Buffer
	err := runExport(sourceFlags{src: root, files: []string{ctl}}, checkOpts{lang: "spring-boot"}, "", "json", nil, &buf, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"openapi": "3.0.3"`) && !strings.Contains(buf.String(), `"openapi":"3.0.3"`) {
		t.Fatalf("missing openapi version: %s", buf.String()[:min(200, len(buf.String()))])
	}
	if !strings.Contains(buf.String(), "components") {
		t.Fatal("missing components")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}