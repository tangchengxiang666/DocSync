package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func demoPaths(t *testing.T) (src, spec string) {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(root, "..", "..")
	src = filepath.Join(root, "examples", "spring-boot-demo", "src", "main", "java")
	spec = filepath.Join(root, "examples", "spring-boot-demo", "openapi.yaml")
	return src, spec
}

func TestRunCheckDemoExitCodes(t *testing.T) {
	src, spec := demoPaths(t)
	code, err := runCheck(sourceFlags{src: src, spec: spec}, "text", "breaking", true, ioDiscard{})
	if err != nil || code != 1 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	code, err = runCheck(sourceFlags{src: src, spec: spec}, "json", "none", true, ioDiscard{})
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestInvalidFailOn(t *testing.T) {
	code, err := runCheck(sourceFlags{src: "x", spec: "y"}, "text", "bogus", true, ioDiscard{})
	if err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestInvalidFormat(t *testing.T) {
	code, err := runCheck(sourceFlags{src: "x", spec: "y"}, "xml", "none", true, ioDiscard{})
	if err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestMissingRequiredFlags(t *testing.T) {
	var buf bytes.Buffer
	code, err := runCheck(sourceFlags{}, "text", "none", true, &buf)
	if err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestDocSourceMutualExclusion(t *testing.T) {
	_, err := runCheck(sourceFlags{src: "s", spec: "a", specURL: "b"}, "text", "none", true, ioDiscard{})
	if err == nil {
		t.Fatal("expected mutual exclusion error")
	}
}

func TestPatchOutput(t *testing.T) {
	src, spec := demoPaths(t)
	var buf bytes.Buffer
	err := runPatch(sourceFlags{src: src, spec: spec}, "", "json", nil, false, 0, false, &buf, ioDiscard{})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["openapi"] != "3.0.3" {
		t.Fatalf("openapi=%v", doc["openapi"])
	}
	paths, _ := doc["paths"].(map[string]any)
	if paths["/social/report/{id}"] != nil {
		t.Fatalf("unchanged path included")
	}
}

func TestGitDiffAndStagedExclusive(t *testing.T) {
	_, err := runCheck(sourceFlags{src: "s", spec: "x", gitDiff: "main", gitStaged: true}, "text", "none", true, ioDiscard{})
	if err == nil {
		t.Fatal("expected mutual exclusion")
	}
}

func TestPatchSyncApifoxWithSpec(t *testing.T) {
	t.Setenv("APIFOX_ACCESS_TOKEN", "dummy")
	src, spec := demoPaths(t)
	var out, errOut bytes.Buffer
	err := runPatch(sourceFlags{
		src: src, spec: spec, apifoxProject: "12345",
	}, "", "json", nil, true, 0, true, &out, &errOut)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(out.Bytes()) {
		t.Fatalf("out=%s errOut=%s", out.String(), errOut.String())
	}
}

func TestCheckSpecURL(t *testing.T) {
	src, _ := demoPaths(t)
	specPath := filepath.Join(filepath.Dir(src), "..", "..", "openapi.yaml")
	data, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	var buf bytes.Buffer
	code, err := runCheck(sourceFlags{src: src, specURL: srv.URL}, "json", "none", true, &buf)
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%s", code, err, buf.String())
	}
	if !strings.Contains(buf.String(), "checkedEndpoints") {
		t.Fatalf("out=%s", buf.String())
	}
}

type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }