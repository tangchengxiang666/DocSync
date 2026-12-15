package springbootdemo

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDemoDrift(t *testing.T) {
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "docsync")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "./cmd/docsync")
	build.Dir = root
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	demo := filepath.Join(root, "examples", "spring-boot-demo")
	spec := filepath.Join(demo, "openapi.yaml")
	src := filepath.Join(demo, "src", "main", "java")

	cmd := exec.Command(bin, "check", "--src", src, "--spec", spec, "--format", "text", "--no-color", "--ui-lang", "en")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			// expected
		} else {
			t.Fatalf("check: %v\n%s", err, out)
		}
	} else {
		t.Fatal("expected exit 1")
	}
	text := string(out)
	for _, frag := range []string{
		"requestBody.startTime",
		"auditorAvatarId",
		"missing in OpenAPI spec",
		"legacy",
	} {
		if !strings.Contains(text, frag) {
			t.Fatalf("output missing %q:\n%s", frag, text)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, "GET /social/report/{id}") && strings.HasPrefix(strings.TrimSpace(line), "[") {
			t.Fatalf("GET by id should have zero drift, got line: %s", line)
		}
	}
}

func findRepoRoot() (string, error) {
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	return filepath.Abs(filepath.Join(dir, "..", ".."))
}