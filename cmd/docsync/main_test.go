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

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/config"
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

func TestPatchOutputCannotOverwriteSource(t *testing.T) {
	src, spec := demoPaths(t)
	orig, err := os.ReadFile(spec)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"patch", "apply", "dry-run"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "openapi.yaml")
			if err := os.WriteFile(path, orig, 0o644); err != nil {
				t.Fatal(err)
			}
			err := runPatch(sourceFlags{src: src, spec: path}, checkOpts{}, path, "json", nil,
				patchSyncOpts{}, 0, "", "", "", "", mode == "dry-run", mode == "apply", false, ioDiscard{}, ioDiscard{})
			if err == nil || !strings.Contains(err.Error(), "--output") {
				t.Errorf("expected conflicting output error, got %v", err)
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, orig) {
				t.Fatalf("input file changed, read error: %v", err)
			}
		})
	}
}

func TestApplyRejectsSwaggerEvenWithoutDrift(t *testing.T) {
	dir := t.TempDir()
	src := "from fastapi import FastAPI\napp = FastAPI()\n@app.get('/ping')\ndef ping():\n    pass\n"
	if err := os.WriteFile(filepath.Join(dir, "api.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	spec := filepath.Join(dir, "swagger.yaml")
	for _, version := range []string{`"2.0"`, "2.0", "2"} {
		data := "swagger: " + version + "\npaths:\n  /ping:\n    get: {}\n"
		if err := os.WriteFile(spec, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := runPatch(sourceFlags{src: dir, spec: spec}, checkOpts{lang: "fastapi"}, "", "json", nil,
			patchSyncOpts{}, 0, "", "", "", "", false, true, false, &out, ioDiscard{})
		if err == nil || !strings.Contains(err.Error(), "Swagger 2.0") || out.Len() != 0 {
			t.Errorf("version=%s err=%v stdout=%s", version, err, out.String())
		}
		if got, err := os.ReadFile(spec); err != nil || string(got) != data {
			t.Errorf("version=%s original document modified: %v", version, err)
		}
	}
}

func TestPatchApplyOnlyPrintsSummaryToStderr(t *testing.T) {
	src, demo := demoPaths(t)
	data, err := os.ReadFile(demo)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	spec := filepath.Join(dir, "api.yaml")
	if err := os.WriteFile(spec, data, 0o644); err != nil {
		t.Fatal(err)
	}
	var out, log bytes.Buffer
	apply := func(output string) {
		t.Helper()
		out.Reset()
		log.Reset()
		err := runPatch(sourceFlags{src: src, spec: spec}, checkOpts{}, output, "json", nil,
			patchSyncOpts{}, 0, "", "", "", "", false, true, false, &out, &log)
		if err != nil || out.Len() != 0 {
			t.Fatalf("apply error=%v, stdout bytes=%d", err, out.Len())
		}
	}
	apply("")
	if !strings.Contains(log.String(), "Merged patch") {
		t.Errorf("expected summary on stderr, got %q", log.String())
	}
	apply("")
	output := filepath.Join(dir, "patch.json")
	apply(output)
	if b, err := os.ReadFile(output); err != nil || !json.Valid(b) {
		t.Fatalf("missing explicit output: %v", err)
	}
}

func TestPostmanCheckApplyCheck(t *testing.T) {
	dir := t.TempDir()
	const src = `from fastapi import FastAPI
from pydantic import BaseModel

class User(BaseModel):
    name: str
    age: int

app = FastAPI()
@app.post("/users", response_model=User)
def add(user: User):
    pass
@app.get("/users/{id}", response_model=User)
def get(id: int):
    pass
`
	const body = `{"mode":"raw","raw":"{\"name\":\"Alice\",\"age\":23}","options":{"raw":{"language":"json"}}}`
	const collection = `{"info":{"name":"Demo"},"item":[
		{"name":"add","request":{"method":"POST","url":"/users","body":` + body + `}},
		{"name":"get","request":{"method":"GET","url":{"raw":"{{baseUrl}}/users/:id","path":["users",":id"]}}}
	]}` + "\n"
	sf := sourceFlags{src: dir, postmanCollection: filepath.Join(dir, "users.json")}
	if err := os.WriteFile(filepath.Join(dir, "api.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sf.postmanCollection, []byte(collection), 0o644); err != nil {
		t.Fatal(err)
	}
	co := checkOpts{lang: "fastapi"}
	check := func(wantDrifted int) {
		t.Helper()
		var out bytes.Buffer
		code, err := runCheck(sf, co, "json", "breaking", true, &out)
		var report struct{ CheckedEndpoints, DriftedEndpoints int }
		if err != nil || code != 0 || json.Unmarshal(out.Bytes(), &report) != nil ||
			report.CheckedEndpoints != 2 || report.DriftedEndpoints != wantDrifted {
			t.Fatalf("code=%d err=%v report=%s", code, err, out.String())
		}
	}
	apply := func() []byte {
		t.Helper()
		var out bytes.Buffer
		err := runPatch(sf, co, "", "json", nil, patchSyncOpts{}, 0, "", "", "", "", false, true, false, &out, ioDiscard{})
		if err != nil || out.Len() != 0 {
			t.Fatalf("apply error=%v, stdout=%s", err, out.String())
		}
		data, err := os.ReadFile(sf.postmanCollection)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	check(2) // Missing responses only. Neither requiredness nor :id is a breaking change.
	first := apply()
	check(0)
	if !bytes.Contains(first, []byte(`\"Alice\"`)) || !bytes.Contains(first, []byte(`"language":"json"`)) {
		t.Errorf("updating responses discarded the manual request example: %s", first)
	}
	if !bytes.Equal(first, apply()) {
		t.Error("applying the same changes twice modified the collection")
	}
}

func TestChangelogUsesResolvedLanguage(t *testing.T) {
	src, spec := demoPaths(t)
	t.Setenv("LC_ALL", "C.UTF-8")
	t.Setenv("DOCSYNC_LANG", "")
	for _, tc := range []struct{ lang, title string }{
		{"", "# API changelog for frontend"}, {"auto", "# API changelog for frontend"}, {"zh", "# 联调变更通知"},
	} {
		var out bytes.Buffer
		err := runChangelog(sourceFlags{src: src, spec: spec}, checkOpts{uiLang: tc.lang}, "", "markdown", "", "", "", "", "", &out, ioDiscard{})
		if err != nil || !strings.HasPrefix(out.String(), tc.title) {
			t.Errorf("lang=%q, err=%v, heading=%q", tc.lang, err, strings.SplitN(out.String(), "\n", 2)[0])
		}
	}
}

func TestDryRunPreviewsWithoutTruncatingOutput(t *testing.T) {
	src, spec := demoPaths(t)
	path := filepath.Join(t.TempDir(), "preview.json")
	if err := os.WriteFile(path, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	var preview bytes.Buffer
	if err := runPatch(sourceFlags{src: src, spec: spec}, checkOpts{}, path, "json", nil,
		patchSyncOpts{}, 0, "", "", "", "", true, false, false, &preview, ioDiscard{}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "keep" || !json.Valid(preview.Bytes()) {
		t.Fatalf("dry-run must only preview on stdout, output=%q err=%v", got, err)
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
