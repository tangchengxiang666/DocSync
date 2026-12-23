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

	"github.com/tangchengxiang666/DocSync/internal/config"
	"github.com/spf13/cobra"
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
	code, err := runCheck(sourceFlags{src: src, spec: spec}, checkOpts{}, "text", "breaking", true, ioDiscard{})
	if err != nil || code != 1 {
		t.Fatalf("code=%d err=%v", code, err)
	}
	code, err = runCheck(sourceFlags{src: src, spec: spec}, checkOpts{}, "json", "none", true, ioDiscard{})
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestInvalidFailOn(t *testing.T) {
	code, err := runCheck(sourceFlags{src: "x", spec: "y"}, checkOpts{}, "text", "bogus", true, ioDiscard{})
	if err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestInvalidFormat(t *testing.T) {
	code, err := runCheck(sourceFlags{src: "x", spec: "y"}, checkOpts{}, "xml", "none", true, ioDiscard{})
	if err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestMissingRequiredFlags(t *testing.T) {
	var buf bytes.Buffer
	code, err := runCheck(sourceFlags{}, checkOpts{}, "text", "none", true, &buf)
	if err == nil || code != 2 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestDocSourceMutualExclusion(t *testing.T) {
	_, err := runCheck(sourceFlags{src: "s", spec: "a", specURL: "b"}, checkOpts{}, "text", "none", true, ioDiscard{})
	if err == nil {
		t.Fatal("expected mutual exclusion error")
	}
}

func TestPatchOutput(t *testing.T) {
	src, spec := demoPaths(t)
	var buf bytes.Buffer
	err := runPatch(sourceFlags{src: src, spec: spec}, checkOpts{}, "", "json", nil, patchSyncOpts{}, 0, "", "", "", "", false, false, false, &buf, ioDiscard{})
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
	_, err := runCheck(sourceFlags{src: "s", spec: "x", gitDiff: "main", gitStaged: true}, checkOpts{}, "text", "none", true, ioDiscard{})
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
	}, checkOpts{}, "", "json", nil, patchSyncOpts{apifox: true}, 0, "", "", "", "", true, false, false, &out, &errOut)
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
	code, err := runCheck(sourceFlags{src: src, specURL: srv.URL}, checkOpts{}, "json", "none", true, &buf)
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%s", code, err, buf.String())
	}
	if !strings.Contains(buf.String(), "checkedEndpoints") {
		t.Fatalf("out=%s", buf.String())
	}
}

type ioDiscard struct{}

func (ioDiscard) Write(p []byte) (int, error) { return len(p), nil }

func TestCheckFromDocsyncrcOnly(t *testing.T) {
	src, spec := demoPaths(t)
	dir := t.TempDir()
	cfg := "src: " + yamlQuote(src) + "\nspec: " + yamlQuote(spec) + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".docsyncrc.yaml"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := newCheck()
	var sf sourceFlags
	co, _, _, err := mergeCheckOptions(cmd, &sf, filepath.Join(dir, ".docsyncrc.yaml"), "", "json", "none", "")
	if err != nil {
		t.Fatal(err)
	}
	code, err := runCheck(sf, co, "json", "none", true, ioDiscard{})
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v", code, err)
	}
}

func TestCLIPatchesSpecOverConfig(t *testing.T) {
	src, spec := demoPaths(t)
	dir := t.TempDir()
	cfg := "src: " + yamlQuote(src) + "\nspec: " + yamlQuote(spec) + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".docsyncrc.yaml"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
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

	cmd := newCheck()
	var sf sourceFlags
	if _, _, _, err := mergeCheckOptions(cmd, &sf, filepath.Join(dir, ".docsyncrc.yaml"), "", "json", "none", ""); err != nil {
		t.Fatal(err)
	}
	if sf.spec == "" {
		t.Fatal("expected config spec")
	}
	sf.spec = ""
	sf.specURL = srv.URL
	if _, err := sf.docSourceForCompare(false); err != nil {
		t.Fatal(err)
	}
}

func TestPatchSpecWithApifoxInConfigNoMutex(t *testing.T) {
	src, spec := demoPaths(t)
	dir := t.TempDir()
	cfg := "src: " + yamlQuote(src) + "\napifox_project: \"12345\"\n"
	if err := os.WriteFile(filepath.Join(dir, ".docsyncrc.yaml"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(filepath.Join(dir, ".docsyncrc.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	cmd.Flags().String("spec", "", "")
	if err := cmd.Flags().Parse([]string{"--spec", spec}); err != nil {
		t.Fatal(err)
	}
	sf := sourceFlags{src: src, spec: spec}
	applyConfigToFlags(cmd, &sf, loaded, false)
	if sf.apifoxProject != "" {
		t.Fatalf("apifox should not apply when --spec is explicit: %+v", sf)
	}
	if _, err := sf.docSourceForCompare(false); err != nil {
		t.Fatal(err)
	}
}

func TestPatchUnmatchedEndpointsFailsWithoutWritingOutput(t *testing.T) {
	src, spec := demoPaths(t)
	outPath := filepath.Join(t.TempDir(), "should_not_exist.json")
	var outBuf, errBuf bytes.Buffer
	err := runPatch(
		sourceFlags{src: src, spec: spec},
		checkOpts{lang: "spring-boot", uiLang: "zh"},
		outPath, "json", []string{"POST /social/report/pagexxx"},
		patchSyncOpts{}, 0, "", "", "", "", false, false, false, &outBuf, &errBuf,
	)
	if err == nil {
		t.Fatal("expected error when --endpoints matches 0 drifted endpoints")
	}
	if !strings.Contains(err.Error(), "未匹配到任何漂移端点") {
		t.Fatalf("expected localized zh error, got %q", err.Error())
	}
	if _, statErr := os.Stat(outPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected output file not to be created on unmatched --endpoints")
	}
}

func yamlQuote(p string) string {
	return "\"" + strings.ReplaceAll(filepath.ToSlash(p), "\\", "/") + "\""
}