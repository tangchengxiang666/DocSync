package patch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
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

func TestApplyRejectsNumericSwaggerWithoutWriting(t *testing.T) {
	for name, spec := range map[string]string{
		"swagger.yaml": "swagger: 2.0\npaths: {}\n",
		"integer.yaml": "swagger: 2\npaths: {}\n",
		"swagger.json": `{"swagger":2.0,"paths":{}}`,
		"short.yaml":   "swagger: '2'\npaths: {}\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(path, []byte(spec), 0o644); err != nil {
				t.Fatal(err)
			}
			err := ApplyToSpecFile(path, []byte(`{"paths":{"/new":{"get":{}}}}`))
			if err == nil || !strings.Contains(err.Error(), "Swagger 2.0") {
				t.Errorf("expected Swagger 2.0 rejection, got %v", err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != spec {
				t.Fatalf("original spec changed: %s (%v)", got, err)
			}
		})
	}
}

func TestMergePreservesJSONNumberPrecision(t *testing.T) {
	orig := []byte(`{"openapi":"3.0.3","paths":{"/old":{"get":{"x-id":9223372036854775807}}}}`)
	patch := []byte(`{"paths":{"/new":{"post":{"x-id":9007199254740993}}}}`)
	out, err := MergeSpecBytes(orig, true, patch)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"9223372036854775807", "9007199254740993"} {
		if !strings.Contains(string(out), `"x-id": `+n) {
			t.Errorf("number %s changed in %s", n, out)
		}
	}
}

func TestMergeRequiredListAndLiteralPropertyNames(t *testing.T) {
	orig := []byte(`{"openapi":"3.0.3","paths":{},"components":{"schemas":{"Model":{"type":"object","required":["properties"],"properties":{"properties":{"type":"integer"},"required":{"type":"string"}}}}}}`)
	patch := []byte(`{"components":{"schemas":{"Model":{"type":"object","properties":{"properties":{"type":"string"}}}}}}`)
	for _, isJSON := range []bool{true, false} {
		out, err := MergeSpecBytes(orig, isJSON, patch)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := parseSpecMap(out)
		if err != nil {
			t.Fatal(err)
		}
		model := doc["components"].(map[string]any)["schemas"].(map[string]any)["Model"].(map[string]any)
		if _, ok := model["required"]; ok || model["properties"].(map[string]any)["required"] == nil {
			t.Errorf("only the stale required list should be removed (json=%t): %s", isJSON, out)
		}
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

func TestPatchChangedShapesConvergeAfterReload(t *testing.T) {
	orig := []byte(`{"openapi":"3.0.3","paths":{"/items":{"get":{"responses":{"200":{
		"description":"OK","content":{"application/json":{"schema":{"type":"object","properties":{
			"tags":{"type":"array","items":{"type":"integer"},"description":"tag list"},
			"counts":{"additionalProperties":{"type":"integer"}},
			"nullable":{"anyOf":[{"type":"null"},{"type":"integer"}]},
			"old":{"oneOf":[{"type":"object"},{"type":"object"}]},
			"choice":{"type":"string","format":"uuid","description":"choice label"},
			"label":{"type":"object","required":["text"],"properties":{"text":{"type":"string"}}},
			"names":{"properties":{"first":{"type":"string"}}}
		}}}}
	}}}}}}`)
	code := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "GET", Path: "/items",
		Responses: map[string]*ir.Schema{"200": {Type: "object", Properties: map[string]*ir.Schema{
			"tags": {Type: "string"}, "label": {Type: "string"},
			"counts": {Type: "string"}, "nullable": {Type: "string"}, "old": {Type: "string"},
			"choice": ir.Union([]*ir.Schema{{Type: "string"}, {Type: "integer"}}),
			"names":  {Type: "array", Items: &ir.Schema{Type: "string"}},
		}}},
	}}}
	for _, isJSON := range []bool{true, false} {
		doc, err := openapi.LoadBytes(orig, isJSON)
		if err != nil {
			t.Fatal(err)
		}
		b, sum, err := Generate(code, diff.Compare(code, doc), Options{ExistingDoc: doc})
		if err != nil || sum.Count != 1 {
			t.Fatalf("expected one patch, got %+v, err=%v", sum, err)
		}
		out, err := MergeSpecBytes(orig, isJSON, b)
		if err != nil {
			t.Fatal(err)
		}
		updated, err := openapi.LoadBytes(out, isJSON)
		if err != nil {
			t.Fatal(err)
		}
		if report := diff.Compare(code, updated); report.DriftedEndpoints != 0 || !strings.Contains(string(out), "tag list") {
			t.Errorf("json=%t unexpected drift or lost metadata: %+v\n%s", isJSON, report.Endpoints, out)
		}
		fields := updated.Endpoints[0].Responses["200"].Properties
		if fields["counts"].AdditionalProperties != nil || fields["nullable"].Nullable || fields["old"].Type != "string" ||
			len(fields["choice"].AnyOf) != 2 || fields["choice"].Description != "choice label" || strings.Contains(string(out), "uuid") {
			t.Errorf("json=%t stale constraints or incorrect union: %s", isJSON, out)
		}
	}
}

func TestDictionaryRequiredKeysConverge(t *testing.T) {
	for _, isJSON := range []bool{true, false} {
		for _, valueType := range []string{"integer", "string"} {
			orig := []byte(`{"openapi":"3.0.3","paths":{"/save":{"post":{
				"requestBody":{"required":true,"content":{"application/json":{"schema":{
					"type":"object","required":["legacy"],"additionalProperties":{
						"type":"object","description":"dictionary","required":["old"],
						"additionalProperties":{"type":"` + valueType + `","description":"value help"}
					}
				}}}},"responses":{"200":{"description":"OK"}}}}}}`)
			code := &ir.Contract{Endpoints: []ir.Endpoint{{Method: "POST", Path: "/save",
				RequestBody: &ir.Schema{Type: "object", AdditionalProperties: &ir.Schema{
					Type: "object", AdditionalProperties: &ir.Schema{Type: "integer"},
				}},
			}}}
			doc, err := openapi.LoadBytes(orig, isJSON)
			if err != nil {
				t.Fatal(err)
			}
			before := doc.Endpoints[0].RequestBody
			if !before.Properties["legacy"].Required || before.AdditionalProperties.Required || !before.AdditionalProperties.Properties["old"].Required {
				t.Fatalf("required names must not affect all values: %+v", before)
			}
			report := diff.Compare(code, doc)
			if report.DriftedEndpoints != 1 {
				t.Fatalf("missing dictionary drift: %s", orig)
			}
			b, sum, err := Generate(code, report, Options{ExistingDoc: doc})
			if err != nil || sum.Count != 1 {
				t.Fatalf("patch: %+v %v", sum, err)
			}
			out, err := MergeSpecBytes(orig, isJSON, b)
			if err != nil {
				t.Fatal(err)
			}
			reloaded, err := openapi.LoadBytes(out, isJSON)
			if err != nil {
				t.Fatal(err)
			}
			op := reloaded.Endpoints[0]
			if report := diff.Compare(code, reloaded); report.DriftedEndpoints != 0 ||
				op.RequestBodyRequired == nil || !*op.RequestBodyRequired ||
				op.RequestBody.AdditionalProperties.Description != "dictionary" ||
				op.RequestBody.AdditionalProperties.AdditionalProperties.Description != "value help" {
				t.Fatalf("json=%t leftover drift or lost metadata: %+v\n%s", isJSON, report.Endpoints, out)
			}
		}
	}
}

func TestDictionaryOverlayPreservesExplicitRequiredKeys(t *testing.T) {
	orig := []byte(`{"openapi":"3.0.3","paths":{"/map":{"post":{"requestBody":{"content":{"application/json":{"schema":{
		"type":"object","properties":{"named":{"type":"integer"}},"required":["legacy","named"],"additionalProperties":{"type":"string"}
	}}}}}}}}`)
	overlay := []byte(`{"openapi":"3.0.3","paths":{"/map":{"post":{"requestBody":{"content":{"application/json":{"schema":{
		"type":"object","additionalProperties":{"type":"integer"}
	}}}}}}}}`)
	for _, isJSON := range []bool{true, false} {
		out, err := MergeSpecBytes(orig, isJSON, overlay)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := openapi.LoadBytes(out, isJSON)
		if err != nil {
			t.Fatal(err)
		}
		props := doc.Endpoints[0].RequestBody.Properties
		if len(props) != 1 || props["named"] == nil || !props["named"].Required || strings.Contains(string(out), "legacy") {
			t.Fatalf("json=%t wrong required list: %s", isJSON, out)
		}
	}
}
