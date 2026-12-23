package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func demoPaths(t *testing.T) (src, spec string) {
	t.Helper()
	root, _ := os.Getwd()
	root = filepath.Join(root, "..", "..")
	return filepath.Join(root, "examples", "spring-boot-demo", "src", "main", "java"),
		filepath.Join(root, "examples", "spring-boot-demo", "openapi.yaml")
}

func TestMCPE2E(t *testing.T) {
	src, spec := demoPaths(t)
	var stdin bytes.Buffer
	writeReq := func(method string, id int, params any) {
		b, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": id, "method": method, "params": params,
		})
		stdin.Write(b)
		stdin.WriteByte('\n')
	}
	writeReq("initialize", 1, map[string]any{"protocolVersion": defaultProtocolVersion})
	stdin.WriteString(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")
	writeReq("tools/list", 2, map[string]any{})
	writeReq("tools/call", 3, map[string]any{
		"name":      "check_api_drift",
		"arguments": map[string]any{"src": src, "spec": spec},
	})
	writeReq("tools/call", 4, map[string]any{
		"name":      "generate_openapi_patch",
		"arguments": map[string]any{"src": src, "spec": spec, "format": "json"},
	})
	var stdout bytes.Buffer
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		var resp jsonRPCResponse
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Error != nil {
			t.Fatalf("rpc error: %+v line=%s", resp.Error, line)
		}
	}
}

func TestInitializeProtocolNegotiation(t *testing.T) {
	tests := []struct {
		name        string
		requestLine string
		wantVersion string
		wantErrCode int
	}{
		{
			name:        "latest supported version 2025-06-18",
			requestLine: `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
			wantVersion: "2025-06-18",
		},
		{
			name:        "supported version 2025-03-26",
			requestLine: `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
			wantVersion: "2025-03-26",
		},
		{
			name:        "legacy version 2024-11-05 compatibility",
			requestLine: `{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
			wantVersion: "2024-11-05",
		},
		{
			name:        "unsupported version falls back to default",
			requestLine: `{"jsonrpc":"2.0","id":4,"method":"initialize","params":{"protocolVersion":"2099-01-01"}}`,
			wantVersion: defaultProtocolVersion,
		},
		{
			name:        "omitted params falls back to default",
			requestLine: `{"jsonrpc":"2.0","id":5,"method":"initialize"}`,
			wantVersion: defaultProtocolVersion,
		},
		{
			name:        "invalid params returns invalid params error",
			requestLine: `{"jsonrpc":"2.0","id":6,"method":"initialize","params":"bad"}`,
			wantErrCode: -32602,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout bytes.Buffer
			if err := NewServer().Serve(strings.NewReader(tc.requestLine+"\n"), &stdout); err != nil {
				t.Fatal(err)
			}
			var resp struct {
				Result struct {
					ProtocolVersion string         `json:"protocolVersion"`
					Capabilities    map[string]any `json:"capabilities"`
					ServerInfo      struct {
						Name    string `json:"name"`
						Version string `json:"version"`
					} `json:"serverInfo"`
				} `json:"result"`
				Error *jsonRPCError `json:"error"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
				t.Fatalf("unmarshal response %q: %v", stdout.String(), err)
			}
			if tc.wantErrCode != 0 {
				if resp.Error == nil || resp.Error.Code != tc.wantErrCode {
					t.Fatalf("error = %+v, want code %d", resp.Error, tc.wantErrCode)
				}
				return
			}
			if resp.Error != nil {
				t.Fatalf("unexpected error: %+v", resp.Error)
			}
			if resp.Result.ProtocolVersion != tc.wantVersion {
				t.Errorf("protocolVersion = %q, want %q", resp.Result.ProtocolVersion, tc.wantVersion)
			}
			if _, ok := resp.Result.Capabilities["tools"]; !ok {
				t.Errorf("expected capabilities.tools to be present: %+v", resp.Result.Capabilities)
			}
			if resp.Result.ServerInfo.Name != "docsync" || resp.Result.ServerInfo.Version == "" {
				t.Errorf("unexpected serverInfo: %+v", resp.Result.ServerInfo)
			}
		})
	}
}

func TestListToolsAnnotations(t *testing.T) {
	request := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n")
	var stdout bytes.Buffer
	if err := NewServer().Serve(request, &stdout); err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result struct {
			Tools []struct {
				Name        string         `json:"name"`
				Title       string         `json:"title"`
				Annotations map[string]any `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}

	wantReadOnly := map[string]bool{
		"check_api_drift":        true,
		"generate_openapi_patch": true,
		"sync_to_apifox":         false,
		"sync_api_docs":          false,
		"export_openapi":         true,
		"diff_api_contracts":     true,
		"generate_api_changelog": true,
		"inspect_project":        true,
		"list_api_endpoints":     true,
		"get_api_detail":         true,
	}
	for _, tool := range resp.Result.Tools {
		readOnly, ok := wantReadOnly[tool.Name]
		if !ok {
			t.Fatalf("unexpected or duplicate tool %q", tool.Name)
		}
		delete(wantReadOnly, tool.Name)
		if tool.Title == "" {
			t.Errorf("%s.title is empty", tool.Name)
		}
		if title, _ := tool.Annotations["title"].(string); title == "" {
			t.Errorf("%s.annotations.title is empty", tool.Name)
		}
		for key, want := range map[string]bool{
			"readOnlyHint":    readOnly,
			"destructiveHint": !readOnly,
			"idempotentHint":  readOnly,
			"openWorldHint":   !readOnly || tool.Name == "check_api_drift" || tool.Name == "generate_openapi_patch" || tool.Name == "generate_api_changelog",
		} {
			if got := tool.Annotations[key]; got != want {
				t.Errorf("%s.annotations.%s = %v, want %t", tool.Name, key, got, want)
			}
		}
	}
	if len(wantReadOnly) != 0 {
		t.Errorf("missing tools: %v", wantReadOnly)
	}
}

func TestToolCallUnknown(t *testing.T) {
	var stdin, stdout bytes.Buffer
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "nope", "arguments": map[string]any{}},
	})
	stdin.Write(append(b, '\n'))
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "isError") {
		t.Fatalf("%s", stdout.String())
	}
}

func TestNotificationNoResponse(t *testing.T) {
	var stdin, stdout bytes.Buffer
	stdin.WriteString(`{"jsonrpc":"2.0","method":"notifications/foo","params":{}}` + "\n")
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected no stdout, got %q", stdout.String())
	}
}

func TestGeneratePatchReturnsValidJSON(t *testing.T) {
	src, spec := demoPaths(t)
	var stdin, stdout bytes.Buffer
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name":      "generate_openapi_patch",
			"arguments": map[string]any{"src": src, "spec": spec, "format": "json"},
		},
	})
	stdin.Write(append(b, '\n'))
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result toolResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Result.Content) < 2 {
		t.Fatal("expected summary and patch content blocks")
	}
	if !json.Valid([]byte(resp.Result.Content[1].Text)) {
		t.Fatalf("invalid json patch: %s", resp.Result.Content[1].Text)
	}
}

func TestCheckDriftJSONFormatNotToolError(t *testing.T) {
	src, spec := demoPaths(t)
	var stdin, stdout bytes.Buffer
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name":      "check_api_drift",
			"arguments": map[string]any{"src": src, "spec": spec, "format": "json"},
		},
	})
	stdin.Write(append(b, '\n'))
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result toolResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Result.IsError {
		t.Fatalf("isError=true with json format")
	}
	if !strings.Contains(resp.Result.Content[0].Text, "breakingCount") {
		t.Fatalf("%s", resp.Result.Content[0].Text)
	}
}

func TestSyncApifoxDefaultDryRunTrue(t *testing.T) {
	var importHits int32
	exportBody := `{"data":{"openapi":"3.0.3","paths":{"/social/report/page":{"post":{"responses":{"200":{"description":"ok"}}}}}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "import-openapi") {
			atomic.AddInt32(&importHits, 1)
		}
		if strings.Contains(r.URL.Path, "export-openapi") {
			_, _ = io.WriteString(w, exportBody)
		}
	}))
	defer srv.Close()

	src, _ := demoPaths(t)
	var stdin, stdout bytes.Buffer
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name": "sync_to_apifox",
			"arguments": map[string]any{
				"src": src, "apifox_project_id": "p1", "apifox_token": "tok", "apifox_base_url": srv.URL,
			},
		},
	})
	stdin.Write(append(b, '\n'))
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&importHits) != 0 {
		t.Fatalf("import hits=%d", importHits)
	}
}

func TestSyncApifoxDryRunFalse(t *testing.T) {
	var importHits int32
	exportBody := `{"data":{"openapi":"3.0.3","paths":{"/social/report/page":{"post":{"responses":{"200":{"description":"ok"}}}}}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "import-openapi") {
			atomic.AddInt32(&importHits, 1)
			_, _ = io.WriteString(w, `{"ok":true}`)
			return
		}
		if strings.Contains(r.URL.Path, "export-openapi") {
			_, _ = io.WriteString(w, exportBody)
		}
	}))
	defer srv.Close()

	src, _ := demoPaths(t)
	dry := false
	var stdin, stdout bytes.Buffer
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name": "sync_to_apifox",
			"arguments": map[string]any{
				"src": src, "apifox_project_id": "p1", "apifox_token": "tok",
				"apifox_base_url": srv.URL, "dry_run": dry,
			},
		},
	})
	stdin.Write(append(b, '\n'))
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&importHits) != 1 {
		t.Fatalf("import hits=%d", importHits)
	}
}

func TestMCPConfigProvidesSrc(t *testing.T) {
	root, _ := os.Getwd()
	root = filepath.Join(root, "..", "..")
	cfg := filepath.Join(t.TempDir(), ".docsyncrc.yaml")
	src := filepath.Join(root, "examples", "spring-boot-demo", "src", "main", "java")
	spec := filepath.Join(root, "examples", "spring-boot-demo", "openapi.yaml")
	if err := os.WriteFile(cfg, []byte("src: "+src+"\nspec: "+spec+"\nparser: spring-boot\nfail_on: none\n"), 0644); err != nil {
		t.Fatal(err)
	}
	var stdin, stdout bytes.Buffer
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name":      "check_api_drift",
			"arguments": map[string]any{"config": cfg, "format": "json"},
		},
	})
	stdin.Write(append(b, '\n'))
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "checkedEndpoints") {
		t.Fatalf("%s", stdout.String())
	}
}

func TestDetectMCPPlatformPrefersRemoteOverSpec(t *testing.T) {
	src, spec := demoPaths(t)
	_ = src
	if got := detectMCPPlatform(toolArgs{Spec: spec, ApifoxProjectID: "p1"}); got != "apifox" {
		t.Fatalf("got %q", got)
	}
	if got := detectMCPPlatform(toolArgs{Spec: spec, PostmanCollection: "uid"}); got != "postman" {
		t.Fatalf("got %q", got)
	}
	if got := detectMCPPlatform(toolArgs{Spec: spec}); got != "spec" {
		t.Fatalf("got %q", got)
	}
}

func TestSyncAPIDocsSpecPlatformDryRun(t *testing.T) {
	src, spec := demoPaths(t)
	var stdin, stdout bytes.Buffer
	b, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{
			"name": "sync_api_docs",
			"arguments": map[string]any{
				"src": src, "spec": spec, "platform": "spec", "dry_run": true,
			},
		},
	})
	stdin.Write(append(b, '\n'))
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	out := stdout.String()
	if !strings.Contains(out, "Preview") || !strings.Contains(out, "Updated") || strings.Contains(out, `"isError":true`) {
		t.Fatalf("%s", out)
	}
}

func TestReadLargeMessage(t *testing.T) {
	var stdin, stdout bytes.Buffer
	big := strings.Repeat("a", 70*1024)
	line, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "ping", "params": map[string]any{"x": big},
	})
	stdin.Write(append(line, '\n'))
	if err := NewServer().Serve(&stdin, &stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), `"result"`) {
		t.Fatalf("%s", stdout.String())
	}
}
