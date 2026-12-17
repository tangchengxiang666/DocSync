package gitdiff

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathExistsInRefRejectsDashRef(t *testing.T) {
	dir := initRepo(t)
	if PathExistsInRef(dir, "-n", "a.txt") {
		t.Fatal("dash ref should not probe git")
	}
}

func TestWorktreeExtractSkipsTempCopy(t *testing.T) {
	dir := initRepo(t)
	java := filepath.Join(dir, "App.java")
	if err := os.WriteFile(java, []byte("class App{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	extracted, ok, cleanup, err := ExtractRefTree(dir, "WORKTREE", ".")
	if err != nil || !ok {
		t.Fatalf("err=%v ok=%v", err, ok)
	}
	repo, _ := RepoRoot(dir)
	if filepath.Clean(extracted) != filepath.Clean(repo) {
		t.Fatalf("got %q want repo root %q", extracted, repo)
	}
	cleanup()
	if _, err := os.Stat(repo); err != nil {
		t.Fatal("cleanup removed repo root")
	}
}

func TestTarSlipAbsolutePathBlocked(t *testing.T) {
	dest := t.TempDir()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "/etc/passwd", Typeflag: tar.TypeReg, Size: 0}); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	err := untarArchive(dest, &buf)
	if err == nil || !strings.Contains(err.Error(), "tar slip blocked") {
		t.Fatalf("err=%v", err)
	}
}

func TestParseRevArg(t *testing.T) {
	b, h, err := ParseRevArg("main..HEAD")
	if err != nil || b != "main" || h != "HEAD" {
		t.Fatalf("two-dot: %q %q %v", b, h, err)
	}
	b, h, err = ParseRevArg("v1...feature")
	if err != nil || b != "v1" || h != "feature" {
		t.Fatalf("three-dot: %q %q %v", b, h, err)
	}
	b, h, err = ParseRevArg("main")
	if err != nil || b != "main" || !IsWorktreeRef(h) {
		t.Fatalf("single: %q %q", b, h)
	}
}

func TestExtractRefTreeAndCleanup(t *testing.T) {
	dir := initRepoWithAPI(t)
	sub := "api"
	if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
		t.Fatal(err)
	}
	java := filepath.Join(dir, sub, "Ctl.java")
	if err := os.WriteFile(java, []byte("@RestController\nclass Ctl{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "api")
	ref, err := gitOutput(dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}

	extracted, ok, cleanup, err := ExtractRefTree(dir, ref, filepath.ToSlash(sub))
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected path in ref")
	}
	tmpParent := extracted
	defer cleanup()
	if _, err := os.Stat(filepath.Join(extracted, filepath.FromSlash(sub), "Ctl.java")); err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := os.Stat(tmpParent); !os.IsNotExist(err) {
		t.Fatalf("temp dir still exists: %v", err)
	}
}

func initRepoWithAPI(t *testing.T) string {
	t.Helper()
	dir := initRepo(t)
	return dir
}

func TestVerifyRefRejectsDash(t *testing.T) {
	dir := initRepo(t)
	if err := VerifyRef(dir, "-n"); err == nil {
		t.Fatal("expected error for dash ref")
	}
}

func TestResolveThreeDotBase(t *testing.T) {
	dir := initRepo(t)
	base := filepath.Join(dir, "b.txt")
	_ = os.WriteFile(base, []byte("2"), 0o644)
	runGit(t, dir, "add", "b.txt")
	runGit(t, dir, "commit", "-m", "b")
	runGit(t, dir, "checkout", "-b", "feat")
	_ = os.WriteFile(filepath.Join(dir, "f.txt"), []byte("f"), 0o644)
	runGit(t, dir, "add", "f.txt")
	runGit(t, dir, "commit", "-m", "f")
	mb, err := ResolveThreeDotBase(dir, "HEAD~1", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(mb) == "" {
		t.Fatal("empty merge base")
	}
}