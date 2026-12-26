package fileutil

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestFailedReportDoesNotLeavePartialOutput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report")
	stop := errors.New("render failed")
	fail := func(w io.Writer) error {
		if _, err := io.WriteString(w, "partial"); err != nil {
			t.Fatal(err)
		}
		return stop
	}
	if err := Write(path, fail); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("partial report left behind: %v", err)
	}
	if err := Replace(path, []byte("new")); !os.IsNotExist(err) {
		t.Fatalf("Replace must require an existing target: %v", err)
	}
	if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Create(path, fail); !os.IsExist(err) {
		t.Fatalf("exclusive creation: %v", err)
	}
	if err := Write(path, fail); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "original" {
		t.Fatalf("previous report changed: %q %v", b, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("unexpected files: %v %v", files, err)
	}
	if err := WriteFile(dir, []byte("data")); err == nil {
		t.Fatal("replaced directory")
	}
}

func TestReplacePreservesSymlinkAndMode(t *testing.T) {
	dir := t.TempDir()
	target, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", link); err != nil {
		t.Skip(err)
	}
	old, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckOutput(link, target); err == nil {
		t.Fatal("accepted symlink to input")
	}
	if err := WriteFile(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Readlink(link); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode() != old.Mode() {
		t.Fatalf("target mode changed: %v %v", info, err)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "new" {
		t.Fatalf("target not updated: %q %v", b, err)
	}
}
