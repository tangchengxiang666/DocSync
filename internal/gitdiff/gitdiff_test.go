package gitdiff

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.email", "t@example.com")
	runGit(t, dir, "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "a.txt")
	runGit(t, dir, "commit", "-m", "init")
	return dir
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %s %v", args, out, err)
	}
}

func TestChangedFilesBaseRef(t *testing.T) {
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "b.txt")
	runGit(t, dir, "commit", "-m", "add b")

	if err := os.WriteFile(filepath.Join(dir, "c.txt"), []byte("3"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := ChangedFiles(dir, Options{BaseRef: "HEAD~1"})
	if err != nil {
		t.Fatal(err)
	}
	joined := filepath.Join(dir, "c.txt") + "|" + filepath.Join(dir, "b.txt")
	found := 0
	for _, f := range files {
		if f == filepath.Join(dir, "c.txt") || f == filepath.Join(dir, "b.txt") {
			found++
		}
	}
	if found < 2 {
		t.Fatalf("files=%v want both in %s", files, joined)
	}
}

func TestChangedFilesStaged(t *testing.T) {
	dir := initRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "staged.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "staged.txt")
	files, err := ChangedFiles(dir, Options{Staged: true})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "staged.txt")
	ok := false
	for _, f := range files {
		if f == want {
			ok = true
		}
	}
	if !ok {
		t.Fatalf("files=%v", files)
	}
}

func TestInvalidBaseRef(t *testing.T) {
	_, err := ChangedFiles(".", Options{BaseRef: "--exec=evil"})
	if err == nil {
		t.Fatal("expected error")
	}
	_, err = ChangedFiles(".", Options{BaseRef: "main branch"})
	if err == nil {
		t.Fatal("expected whitespace error")
	}
}