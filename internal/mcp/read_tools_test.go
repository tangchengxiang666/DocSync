package mcp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"gopkg.in/yaml.v3"
)

type readResponse struct {
	Content    []contentBlock  `json:"content"`
	Structured json.RawMessage `json:"structuredContent"`
	IsError    bool            `json:"isError"`
}

// Exercise the actual wire protocol, including negotiation and discovery.
func runReadTool(t *testing.T, version, name string, args map[string]any) readResponse {
	t.Helper()
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	for i, req := range []struct {
		method string
		params any
	}{
		{"initialize", map[string]any{"protocolVersion": version}},
		{"tools/list", map[string]any{}},
		{"tools/call", map[string]any{"name": name, "arguments": args}},
	} {
		if err := enc.Encode(map[string]any{"jsonrpc": "2.0", "id": i + 1, "method": req.method, "params": req.params}); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			in.WriteString(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")
		}
	}
	if err := NewServer().Serve(&in, &out); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	var results [3]json.RawMessage
	for i := range results {
		var response struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *jsonRPCError   `json:"error"`
		}
		if err := dec.Decode(&response); err != nil || response.Error != nil || response.ID != i+1 {
			t.Fatalf("invalid response %d: %+v / %v", i+1, response.Error, err)
		}
		results[i] = response.Result
	}
	var list struct {
		Tools []struct {
			Name         string `json:"name"`
			OutputSchema *struct {
				Required   []string       `json:"required"`
				Properties map[string]any `json:"properties"`
			} `json:"outputSchema"`
		} `json:"tools"`
	}
	var resp readResponse
	if err := json.Unmarshal(results[1], &list); err != nil || len(list.Tools) != 10 {
		t.Fatalf("unexpected tools/list: %d tools, %v", len(list.Tools), err)
	}
	if err := json.Unmarshal(results[2], &resp); err != nil || len(resp.Content) != 1 || resp.Content[0].Text == "" {
		t.Fatalf("missing content: %s, %v", results[2], err)
	}
	for _, tool := range list.Tools {
		if tool.Name != name {
			continue
		}
		if version != defaultProtocolVersion {
			if tool.OutputSchema != nil || len(resp.Structured) != 0 {
				t.Fatal("legacy clients should receive text only")
			}
		} else if !resp.IsError {
			var obj map[string]any
			if err := json.Unmarshal(resp.Structured, &obj); err != nil || tool.OutputSchema == nil || len(tool.OutputSchema.Required) == 0 {
				t.Fatalf("%s: missing structured result/schema: %v", name, err)
			}
			for _, key := range tool.OutputSchema.Required {
				if _, ok := obj[key]; !ok || tool.OutputSchema.Properties[key] == nil {
					t.Errorf("%s: missing required field %q", name, key)
				}
			}
		}
		return resp
	}
	t.Fatalf("tool %s not listed", name)
	return resp
}

func successfulRead(t *testing.T, name string, args map[string]any, value any) string {
	t.Helper()
	result := runReadTool(t, defaultProtocolVersion, name, args)
	if result.IsError {
		t.Fatalf("%s: %s", name, result.Content[0].Text)
	}
	if err := json.Unmarshal(result.Structured, value); err != nil {
		t.Fatal(err)
	}
	return result.Content[0].Text
}

func TestExportOpenAPI(t *testing.T) {
	src, _ := demoPaths(t)
	var doc struct {
		OpenAPI string         `json:"openapi"`
		Paths   map[string]any `json:"paths"`
	}
	data := successfulRead(t, "export_openapi", map[string]any{"src": src}, &doc)
	if doc.OpenAPI != "3.0.3" || len(doc.Paths) != 3 || !json.Valid([]byte(data)) {
		t.Fatalf("unexpected contract: %s", data)
	}
	var filtered, body map[string]any
	data = successfulRead(t, "export_openapi", map[string]any{
		"src": src, "format": "yaml", "files": []string{"com/demo/social/ReportController.java"},
		"endpoints":          []string{"POST /social/report/page"},
		"field_descriptions": map[string]string{"requestBody.pageNo": "页码", "POST /social/report/page": "分页查询"},
	}, &filtered)
	if err := yaml.Unmarshal([]byte(data), &body); err != nil {
		t.Fatal(err)
	}
	if len(filtered["paths"].(map[string]any)) != 1 || !strings.Contains(data, "页码") ||
		!strings.Contains(data, "分页查询") || body["openapi"] != filtered["openapi"] {
		t.Fatalf("wrong filtered YAML: %s", data)
	}
}

func writeFixture(t *testing.T, dir, name, data string) string {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
	return file
}

func putController(t *testing.T, dir, path string) {
	t.Helper()
	writeFixture(t, dir, "DemoController.java", `@RestController
class DemoController {
    @GetMapping("`+path+`")
    public String demo() { return "ok"; }
}
`)
}

func TestDiffAndChangelogDirectories(t *testing.T) {
	base, head := t.TempDir(), t.TempDir()
	putController(t, base, "/old")
	putController(t, head, "/new")
	args := map[string]any{"base_dir": base, "head_dir": head, "format": "markdown", "ui_lang": "zh"}
	var rep diff.Report
	data := successfulRead(t, "diff_api_contracts", args, &rep)
	if rep.Mode != "source" || rep.BreakingCount != 1 || rep.DriftedEndpoints != 2 ||
		rep.BaseRef != base || rep.HeadRef != head || !strings.Contains(data, "/old") || !strings.Contains(data, "/new") {
		t.Fatalf("wrong report: %+v, %s", rep, data)
	}
	var log map[string]any
	data = successfulRead(t, "generate_api_changelog", args, &log)
	if !strings.Contains(data, "破坏性变更") || log["breaking"] == nil || log["added"] == nil {
		t.Fatal(data)
	}
	args["ignore_file"] = writeFixture(t, t.TempDir(), "ignore.txt", "/old\n/new\n")
	args["format"] = "text"
	successfulRead(t, "diff_api_contracts", args, &rep)
	if rep.DriftedEndpoints != 0 {
		t.Fatalf("ignore rules not applied: %+v", rep)
	}
}

func TestDiffDirectoryFileAdded(t *testing.T) {
	base, head := t.TempDir(), t.TempDir()
	writeFixture(t, base, "Other.java", "class Other {}")
	putController(t, head, "/new")
	var rep diff.Report
	successfulRead(t, "diff_api_contracts", map[string]any{
		"base_dir": base, "head_dir": head, "files": []string{"DemoController.java"},
	}, &rep)
	if rep.DriftedEndpoints != 1 || rep.Endpoints[0].Path != "/new" || rep.BreakingCount != 0 {
		t.Fatalf("unexpected filtered diff: %+v", rep)
	}
}

func TestReadToolsGit(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", root, "-c", "user.name=DocSync", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	git("init")
	src := filepath.Join(root, "src")
	putController(t, src, "/before")
	git("add", "src")
	git("commit", "-m", "test: 添加基线接口")
	putController(t, src, "/after")
	git("add", "src")
	git("commit", "-m", "test: 修改接口路径")
	putController(t, src, "/working")
	writeFixture(t, root, ".docsyncrc.yaml", "src: ./src\napifox_project: example\n")
	var rep diff.Report
	text := successfulRead(t, "diff_api_contracts", map[string]any{
		"src": src, "base": "HEAD~1", "head": "HEAD", "three_dot": true, "files": []string{"DemoController.java"},
	}, &rep)
	if rep.BreakingCount != 1 || rep.HeadRef != "HEAD" || strings.Contains(text, "docsync-diff-") || !strings.Contains(text, "/after") || strings.Contains(text, "/working") {
		t.Fatal(text)
	}
	var log map[string]any
	text = successfulRead(t, "generate_api_changelog", map[string]any{"src": src, "base": "HEAD", "format": "json"}, &log)
	if !strings.Contains(text, "/working") || !strings.Contains(text, "/after") || !json.Valid([]byte(text)) {
		t.Fatal(text)
	}
	if data, err := os.ReadFile(filepath.Join(src, "DemoController.java")); err != nil || !bytes.Contains(data, []byte("/working")) {
		t.Fatal("working tree changed")
	}
}

func TestReadToolsWithConfigAndRemoteSpec(t *testing.T) {
	src, spec := demoPaths(t)
	data, err := os.ReadFile(spec)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("unexpected request %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write(data)
	}))
	defer srv.Close()
	cfg := writeFixture(t, t.TempDir(), ".docsyncrc.yml", "src: "+filepath.ToSlash(src)+"\nspec_url: "+srv.URL+"/?key=private-value\nui_lang: zh\n")
	args := map[string]any{"config": cfg}
	var doc map[string]any
	successfulRead(t, "export_openapi", args, &doc)
	var info projectInspection
	text := successfulRead(t, "inspect_project", args, &info)
	if calls.Load() != 0 || strings.Contains(text, "private-value") || info.Parser != "spring-boot" {
		t.Fatal(text)
	}
	var log map[string]any
	text = successfulRead(t, "generate_api_changelog", args, &log)
	if calls.Load() != 1 || !strings.Contains(text, "联调变更通知") || log["deprecated"] == nil || log["breaking"] == nil {
		t.Fatal(text)
	}
	args["spec"] = spec
	args["format"] = "json"
	text = successfulRead(t, "generate_api_changelog", args, &log)
	if calls.Load() != 1 || !json.Valid([]byte(text)) {
		t.Fatal(text)
	}
}

func TestInspectProject(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src", "main", "java")
	putController(t, src, "/demo")
	spec := writeFixture(t, root, "openapi.yaml", "openapi: 3.0.3\n")
	var info projectInspection
	args := map[string]any{"src": root}
	successfulRead(t, "inspect_project", args, &info)
	if info.Src != src || info.Parser != "spring-boot" || info.Spec != spec || info.ConfigPath != "" || len(info.Warnings) != 0 {
		t.Fatalf("unexpected project: %+v", info)
	}
	var suggestion map[string]string
	if err := yaml.Unmarshal([]byte(info.RecommendedConfig), &suggestion); err != nil || suggestion["spec"] != spec {
		t.Fatal(info.RecommendedConfig)
	}
	if _, err := os.Stat(filepath.Join(root, ".docsyncrc.yaml")); !os.IsNotExist(err) {
		t.Fatal("inspection wrote a config")
	}
	t.Setenv("APIFOX_ACCESS_TOKEN", "")
	t.Setenv("APIFOX_TOKEN", "")
	t.Setenv("POSTMAN_API_KEY", "")
	t.Setenv("YAPI_TOKEN", "private-value")
	t.Setenv("APIPOST_TOKEN", "")
	original := "apifox_project: private-value\npostman_collection: remote-id\nyapi_url: https://example.com/?token=private-value\napipost_project: private-value\n"
	cfg := writeFixture(t, root, ".docsyncrc.yaml", original)
	text := successfulRead(t, "inspect_project", args, &info)
	if strings.Contains(text, "private-value") || info.ConfigPath != cfg || len(info.ConfiguredPlatforms) != 4 ||
		!reflect.DeepEqual(info.MissingEnv, []string{"APIFOX_ACCESS_TOKEN", "POSTMAN_API_KEY", "APIPOST_TOKEN"}) {
		t.Fatal(text)
	}
	if b, err := os.ReadFile(cfg); err != nil || string(b) != original {
		t.Fatal("config was modified")
	}
	writeFixture(t, root, "local.postman_collection.json", "{}")
	writeFixture(t, root, ".docsyncrc.yaml", "postman_collection: ./local.postman_collection.json\n")
	text = successfulRead(t, "inspect_project", args, &info)
	if len(info.MissingEnv) != 0 || !strings.Contains(info.RecommendedConfig, "local.postman_collection.json") {
		t.Fatal(text)
	}
	writeFixture(t, root, ".docsyncrc.yaml", "parser: private-value\n")
	text = successfulRead(t, "inspect_project", args, &info)
	if strings.Contains(text, "private-value") || len(info.Warnings) == 0 {
		t.Fatal(text)
	}
}

func TestReadToolsLegacyNegotiation(t *testing.T) {
	src, _ := demoPaths(t)
	for _, v := range []string{"2024-11-05", "2025-03-26", defaultProtocolVersion} {
		r := runReadTool(t, v, "export_openapi", map[string]any{"src": src})
		if r.IsError || !json.Valid([]byte(r.Content[0].Text)) {
			t.Fatal(r.Content[0].Text)
		}
	}
}

func TestReadToolsRejectInvalidInput(t *testing.T) {
	src, spec := demoPaths(t)
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"export_openapi", map[string]any{"src": src, "format": "xml"}},
		{"export_openapi", map[string]any{"src": src, "output": "ignored.json"}},
		{"export_openapi", map[string]any{"src": src, "endpoints": []string{"GET /missing"}}},
		{"export_openapi", map[string]any{"src": src, "files": []string{"missing.java"}}},
		{"diff_api_contracts", map[string]any{"src": src}},
		{"diff_api_contracts", map[string]any{"base": "HEAD", "head_dir": src}},
		{"diff_api_contracts", map[string]any{"head": "HEAD"}},
		{"diff_api_contracts", map[string]any{"base_dir": src}},
		{"generate_api_changelog", map[string]any{"src": src, "spec": spec, "base": "main"}},
		{"generate_api_changelog", map[string]any{"src": src, "spec": spec, "git_staged": true, "git_diff_base": "HEAD"}},
		{"generate_api_changelog", map[string]any{"src": src, "spec": spec, "webhook": "https://example.com"}},
		{"generate_api_changelog", map[string]any{"src": src, "spec": spec, "ui_lang": "bad"}},
		{"generate_api_changelog", map[string]any{"src": src, "spec": spec, "apifox_project_id": "x"}},
		{"inspect_project", map[string]any{"src": spec}},
		{"inspect_project", map[string]any{"src": nil}},
	} {
		resp := runReadTool(t, defaultProtocolVersion, tc.name, tc.args)
		if !resp.IsError || len(resp.Structured) != 0 {
			t.Errorf("expected tool error for %s %v", tc.name, tc.args)
		}
	}
}

func TestUnknownToolBeforeArgumentsAndEmptyDiffArray(t *testing.T) {
	for _, args := range []string{`{}`, `{"src":"."}`, `{"config":"absent.yaml"}`} {
		if _, err := NewServer().callTool("not_a_tool", json.RawMessage(args)); err == nil || !strings.Contains(err.Error(), "unknown tool") {
			t.Errorf("%s: %v", args, err)
		}
	}
	base, head := t.TempDir(), t.TempDir()
	putController(t, base, "/same")
	putController(t, head, "/same")
	var rep diff.Report
	data := successfulRead(t, "diff_api_contracts", map[string]any{"base_dir": base, "head_dir": head}, &rep)
	if rep.Endpoints == nil || len(rep.Endpoints) != 0 || !strings.Contains(data, `"endpoints": []`) {
		t.Fatalf("expected empty array in both representations: %s", data)
	}
}
