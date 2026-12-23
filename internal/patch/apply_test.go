package patch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMergeSpecBytesPreservesUntouchedPaths(t *testing.T) {
	orig := []byte(`{
  "openapi": "3.0.3",
  "info": {"title": "Demo", "version": "1.0"},
  "servers": [{"url": "https://api.example.com"}],
  "paths": {
    "/users": {
      "get": {"responses": {"200": {"description": "OK"}}},
      "post": {"responses": {"201": {"description": "Created"}}}
    }
  }
}`)
	patch := []byte(`{
  "openapi": "3.0.3",
  "paths": {
    "/users": {
      "post": {"summary": "create", "responses": {"201": {"description": "Created user"}}}
    }
  }
}`)
	out, err := MergeSpecBytes(orig, true, patch)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	servers, _ := doc["servers"].([]any)
	if len(servers) != 1 {
		t.Fatalf("servers lost: %v", doc["servers"])
	}
	paths, _ := doc["paths"].(map[string]any)
	users, _ := paths["/users"].(map[string]any)
	if users["get"] == nil {
		t.Fatal("untouched GET missing")
	}
	post, _ := users["post"].(map[string]any)
	if post["summary"] != "create" {
		t.Fatalf("post not merged: %v", post)
	}
}

func TestMergeSpecBytesYAML(t *testing.T) {
	orig := []byte("openapi: 3.0.3\ninfo:\n  title: Demo\npaths:\n  /health:\n    get:\n      responses:\n        '200':\n          description: OK\n")
	patch := []byte(`{"openapi":"3.0.3","paths":{"/health":{"get":{"summary":"ping","responses":{"200":{"description":"OK"}}}}}}`)
	out, err := MergeSpecBytes(orig, false, patch)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "openapi: 3.0.3") == false {
		t.Fatalf("expected yaml output: %s", out)
	}
}

func TestMergeSpecBytesRejectsSwagger2(t *testing.T) {
	orig := []byte(`{"swagger":"2.0","paths":{"/x":{"get":{"responses":{"200":{"description":"OK"}}}}},"definitions":{"Foo":{"type":"object"}}}`)
	patch := []byte(`{"openapi":"3.0.3","paths":{"/x":{"get":{"deprecated":true}}}}`)
	_, err := MergeSpecBytes(orig, true, patch)
	if err == nil || !strings.Contains(err.Error(), "Swagger 2.0") {
		t.Fatalf("want swagger 2 rejection, got %v", err)
	}
}

func TestMergePathsPreservesOperationMetadata(t *testing.T) {
	orig := []byte(`{
  "openapi": "3.0.3",
  "paths": {
    "/items": {
      "post": {
        "tags": ["Items"],
        "operationId": "createItem",
        "security": [{"bearer": []}],
        "x-custom": true,
        "responses": {"201": {"description": "Created"}}
      }
    }
  }
}`)
	patch := []byte(`{
  "openapi": "3.0.3",
  "paths": {
    "/items": {
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object"}}}},
        "responses": {"201": {"description": "Created with body"}}
      }
    }
  }
}`)
	out, err := MergeSpecBytes(orig, true, patch)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	paths, _ := doc["paths"].(map[string]any)
	items, _ := paths["/items"].(map[string]any)
	post, _ := items["post"].(map[string]any)
	for _, key := range []string{"tags", "operationId", "security", "x-custom", "requestBody"} {
		if post[key] == nil {
			t.Fatalf("missing %s in post: %v", key, post)
		}
	}
}

func TestMergePathsMarkZombiesDeprecatedPreservesFields(t *testing.T) {
	orig := []byte(`{
  "openapi": "3.0.3",
  "paths": {
    "/legacy": {
      "delete": {
        "tags": ["Admin"],
        "operationId": "dropLegacy",
        "summary": "Remove legacy row",
        "responses": {"204": {"description": "No Content"}}
      }
    }
  }
}`)
	patch := []byte(`{
  "openapi": "3.0.3",
  "paths": {
    "/legacy": {
      "delete": {"deprecated": true}
    }
  }
}`)
	out, err := MergeSpecBytes(orig, true, patch)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	_ = json.Unmarshal(out, &doc)
	paths, _ := doc["paths"].(map[string]any)
	leg, _ := paths["/legacy"].(map[string]any)
	del, _ := leg["delete"].(map[string]any)
	if del["deprecated"] != true {
		t.Fatalf("deprecated not set: %v", del)
	}
	if del["operationId"] != "dropLegacy" || del["summary"] != "Remove legacy row" {
		t.Fatalf("metadata lost: %v", del)
	}
}

func TestMergeSpecBytesReplacesRefWithInlineSchema(t *testing.T) {
	origYAML := []byte(`# Header comment
openapi: 3.0.3
info:
  title: Demo # inline comment
paths:
  /reports:
    post:
      responses:
        '200':
          description: OK
          content:
            application/json:
              schema:
                $ref: '#/components/schemas/ResultPageReport'
components:
  schemas:
    ResultPageReport:
      type: object
      properties:
        code:
          type: integer
`)
	patchJSON := []byte(`{
  "openapi": "3.0.3",
  "paths": {
    "/reports": {
      "post": {
        "responses": {
          "200": {
            "description": "OK",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "code": {"type": "integer"},
                    "auditorAvatarId": {"type": "string"}
                  }
                }
              }
            }
          }
        }
      }
    }
  }
}`)
	out, err := MergeSpecBytes(origYAML, false, patchJSON)
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "# Header comment") || !strings.Contains(s, "# inline comment") {
		t.Fatalf("expected comments to be preserved, got:\n%s", s)
	}
	if !strings.Contains(s, "auditorAvatarId") {
		t.Fatalf("expected new field auditorAvatarId, got:\n%s", s)
	}
	if strings.Contains(s, "$ref: '#/components/schemas/ResultPageReport'") {
		t.Fatalf("expected $ref to be replaced by inline schema instead of coexisting, got:\n%s", s)
	}
	if strings.Index(s, "openapi:") > strings.Index(s, "info:") || strings.Index(s, "info:") > strings.Index(s, "paths:") {
		t.Fatalf("expected original top-level key order preserved, got:\n%s", s)
	}
}

func TestApplyToSpecFilePreservesContentAndHandlesExtensionless(t *testing.T) {
	dir := t.TempDir()
	specPath := filepath.Join(dir, "openapi-noext")
	orig := []byte("# keep me\nopenapi: 3.0.3\ninfo:\n  title: Demo\npaths:\n  /ping:\n    get:\n      responses:\n        '200':\n          description: OK\n")
	if err := os.WriteFile(specPath, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	patchJSON := []byte(`{"openapi":"3.0.3","paths":{"/ping":{"get":{"summary":"pong"}}}}`)
	if err := ApplyToSpecFile(specPath, patchJSON); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "# keep me") || !strings.Contains(string(got), "summary: pong") {
		t.Fatalf("unexpected merged file:\n%s", got)
	}
}

func TestMergeSpecBytesDropsStaleFormatOnTypeChange(t *testing.T) {
	origYAML := []byte(`openapi: 3.0.3
paths:
  /reports:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties:
                startTime:
                  type: integer
                  format: int64
      responses:
        '200':
          description: OK
`)
	patchJSON := []byte(`{"openapi":"3.0.3","paths":{"/reports":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"object","properties":{"startTime":{"type":"string"}}}}}}}}}}`)
	out, err := MergeSpecBytes(origYAML, false, patchJSON)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "format: int64") {
		t.Fatalf("expected stale format: int64 removed when type changed to string, got:\n%s", out)
	}
}

