package postman

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter"
	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestPathParametersFromPostmanURL(t *testing.T) {
	for _, url := range []any{
		"{{baseUrl}}/v:ver/users/:id?include=roles",
		map[string]any{"raw": "https://example.com/v:ver/users/:id"},
		map[string]any{"path": []any{"v:ver", "users", ":id"}, "variable": []any{map[string]any{"key": "id"}}},
	} {
		path, params := parsePostmanURL(map[string]any{"url": url})
		if path != "/v{ver}/users/{id}" || len(params) != 2 {
			t.Fatalf("url=%v path=%q params=%+v", url, path, params)
		}
		seen := map[string]bool{}
		for _, p := range params {
			if !p.Required || p.In != "path" || seen[p.Name] || (p.Name != "id" && p.Name != "ver") {
				t.Fatalf("invalid parameter: %+v", p)
			}
			seen[p.Name] = true
		}
	}
}

func TestExampleRequirednessIsUnknownButTypesStillMatter(t *testing.T) {
	body := `{"name":"Alice","age":23,"orders":[{"qty":1}]}`
	request := map[string]any{"method": "POST", "url": "/users", "body": map[string]any{"mode": "raw", "raw": body}}
	doc := &ir.Contract{Endpoints: []ir.Endpoint{*itemRequest(map[string]any{"request": request})}}
	code, err := openapi.LoadBytes([]byte(`{"openapi":"3.0.3","paths":{"/users":{"post":{"requestBody":{"content":{"application/json":{"schema":{
		"type":"object","required":["age","name","orders"],"properties":{
			"age":{"type":"integer"},"name":{"type":"string"},"orders":{"type":"array","items":{
				"type":"object","required":["qty"],"properties":{"qty":{"type":"integer"}}
			}}
		}
	}}}}}}}}`), true)
	if err != nil {
		t.Fatal(err)
	}
	if r := diff.Compare(code, doc); r.DriftedEndpoints != 0 {
		t.Fatalf("inferred false required changes: %+v", r.Endpoints)
	}
	code.Endpoints[0].RequestBody.Properties["age"].Type = "string"
	if r := diff.Compare(code, doc); r.BreakingCount != 1 || len(r.Endpoints[0].Items) != 1 ||
		r.Endpoints[0].Items[0].ChangeType != diff.ChangeTypeTypeChanged {
		t.Fatalf("expected only the real type mismatch, got %+v", r.Endpoints)
	}
}

func TestSyncKeepsOtherSavedResponses(t *testing.T) {
	item := map[string]any{"response": []any{
		map[string]any{"code": json.Number("404"), "body": `{"error":"not found"}`},
		map[string]any{"code": json.Number("200"), "name": "Success", "body": `{"price":"old"}`},
	}}
	want := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{"price": {Type: "number"}}}
	ep := &ir.Endpoint{Responses: map[string]*ir.Schema{"200": want}}
	writeResponseExample(item, ep)
	rows := item["response"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["body"] != `{"error":"not found"}` || rows[1].(map[string]any)["name"] != "Success" {
		t.Fatalf("lost user response metadata: %v", rows)
	}
	if got := parseSavedResponses(rows); !diff.BodyMatches(want, got["200"], false) || got["404"] == nil {
		t.Fatalf("incorrect response schemas after sync: %+v", got)
	}
}

func TestLocalSyncPreservesUnchangedBytesAndMetadata(t *testing.T) {
	const untouched = `{ "name" : "Manual", "x-id":9223372036854775807, "request" : {"url":"{{baseUrl}}/other","method":"GET"} }`
	original := "{\r\n  \"info\": { \"name\" : \"My API\" },\r\n  \"item\": [{\"name\":\"folder\", \"item\": [" +
		untouched + ", " + `{"name":"Old","request":{"method":"GET","url":{"raw":"https://api.example.com/users/:id?keep=1#part","path":["users",":id"]}}}` +
		"]}]\r\n}\r\n"
	path := filepath.Join(t.TempDir(), "demo.json")
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	client := &Client{Collection: path}
	patch := []byte(`{"openapi":"3.0.3","paths":{
		"/users/{id}":{"get":{"summary":"Updated","parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"integer"}}],"responses":{"200":{"description":"OK"}}}},
		"/new":{"post":{"responses":{"200":{"description":"OK"}}}}
	}}`)
	sync := func() []byte {
		t.Helper()
		if _, err := client.Sync(t.Context(), patch, adapter.SyncOptions{TargetFolderPath: "folder"}); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil || !json.Valid(got) {
			t.Fatalf("bad collection: %s (%v)", got, err)
		}
		return got
	}
	got := sync()
	if !bytes.Contains(got, []byte(untouched)) || !bytes.HasSuffix(got, []byte("\r\n")) ||
		bytes.Contains(got, []byte("null")) || strings.Contains(string(got), "{id}") ||
		!bytes.Contains(got, []byte("https://api.example.com/users/:id?keep=1#part")) ||
		!bytes.Contains(got, []byte("Updated")) || !bytes.Contains(got, []byte("/new")) {
		t.Errorf("unexpected changes: %s", got)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o644 {
			t.Errorf("incorrect permissions: %v %v", fi, err)
		}
	}
	if again := sync(); !bytes.Equal(got, again) {
		t.Fatalf("second sync changed the file: %s", again)
	}
}
