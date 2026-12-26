package openapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreserveSuccessfulStatusCodes(t *testing.T) {
	c, err := LoadBytes([]byte(`{"openapi":"3.0.3","paths":{"/x":{"post":{"responses":{
		"201":{"description":"Created","content":{"application/json":{"schema":{"type":"string"}}}},
		"202":{"description":"Accepted","content":{"application/json":{"schema":{"type":"integer"}}}},
		"204":{"description":"No content"}
	}}}}}`), true)
	if err != nil || len(c.Endpoints) != 1 {
		t.Fatalf("contract: %+v, error: %v", c, err)
	}
	responses := c.Endpoints[0].Responses
	empty, ok := responses["204"]
	if len(responses) != 3 || !ok || empty != nil || responses["201"] == nil || responses["201"].Type != "string" ||
		responses["202"] == nil || responses["202"].Type != "integer" {
		t.Errorf("wrong response codes or schemas: %+v", responses)
	}
}

func TestYAMLIntegerStatusCodeKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.yaml")
	yaml := []byte(`openapi: 3.0.0
paths:
  /x:
    get:
      responses:
        200:
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  ok:
                    type: boolean
`)
	if err := os.WriteFile(path, yaml, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := NewLoader(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].Responses["200"] == nil {
		t.Fatalf("%+v", c.Endpoints)
	}
}

func TestCircularRefDoesNotOverflow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.json")
	spec := `{
  "openapi":"3.0.0",
  "paths":{"/x":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/A"}}}}}}}},
  "components":{"schemas":{"A":{"allOf":[{"$ref":"#/components/schemas/A"},{"type":"object","properties":{"x":{"type":"string"}}}]}}}
}`
	if err := os.WriteFile(path, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := NewLoader(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatal("expected endpoint")
	}
}

func TestAllOfRequiredMerge(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.json")
	spec := `{
  "openapi":"3.0.0",
  "paths":{"/x":{"post":{"requestBody":{"content":{"application/json":{"schema":{"allOf":[
    {"$ref":"#/components/schemas/Base"},
    {"type":"object","properties":{"extra":{"type":"string"}},"required":["extra"]}
  ]}}}},"responses":{"204":{"description":"ok"}}}}},
  "components":{"schemas":{"Base":{"type":"object","properties":{"id":{"type":"integer"}},"required":["id"]}}}
}`
	if err := os.WriteFile(path, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := NewLoader(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	body := c.Endpoints[0].RequestBody
	if body == nil || !body.Properties["id"].Required || !body.Properties["extra"].Required {
		t.Fatalf("%+v", body)
	}
}

func TestParamOverrideByOperation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.json")
	spec := `{
  "openapi":"3.0.0",
  "paths":{
    "/items":{
      "parameters":[{"name":"q","in":"query","schema":{"type":"string"}}],
      "get":{
        "parameters":[{"name":"q","in":"query","required":true,"schema":{"type":"integer"}}],
        "responses":{"200":{"description":"ok"}}
      }
    }
  }
}`
	if err := os.WriteFile(path, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := NewLoader(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	var q *int
	for _, p := range c.Endpoints[0].Parameters {
		if p.Name == "q" {
			if p.Schema.Type == "integer" && p.Required {
				ok := 1
				q = &ok
			}
		}
	}
	if q == nil {
		t.Fatalf("params %+v", c.Endpoints[0].Parameters)
	}
}

func TestMultipleRefParameters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.json")
	spec := `{
  "openapi":"3.0.0",
  "paths":{"/x":{"get":{
    "parameters":[
      {"$ref":"#/components/parameters/P1"},
      {"$ref":"#/components/parameters/P2"}
    ],
    "responses":{"200":{"description":"ok"}}
  }}},
  "components":{"parameters":{
    "P1":{"name":"a","in":"query","schema":{"type":"string"}},
    "P2":{"name":"b","in":"header","schema":{"type":"integer"}}
  }}
}`
	if err := os.WriteFile(path, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := NewLoader(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints[0].Parameters) != 2 {
		t.Fatalf("%+v", c.Endpoints[0].Parameters)
	}
}

func TestAllOfRequiredFromRefOnlyBranch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.json")
	spec := `{
  "openapi":"3.0.0",
  "paths":{"/x":{"post":{"requestBody":{"content":{"application/json":{"schema":{"allOf":[
    {"$ref":"#/components/schemas/ReqIds"},
    {"type":"object","properties":{"id":{"type":"integer"},"name":{"type":"string"}}}
  ]}}}},"responses":{"204":{"description":"ok"}}}}},
  "components":{"schemas":{"ReqIds":{"required":["id"]}}}
}`
	if err := os.WriteFile(path, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := NewLoader(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	body := c.Endpoints[0].RequestBody
	if body == nil || body.Properties["id"] == nil || !body.Properties["id"].Required {
		t.Fatalf("%+v", body)
	}
}

func TestRefRFC6901Escape(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spec.json")
	spec := `{
  "openapi":"3.0.0",
  "paths":{"/x":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/foo~1bar"}}}}}}}},
  "components":{"schemas":{"foo/bar":{"type":"object","properties":{"a":{"type":"string"}}}}}
}`
	if err := os.WriteFile(path, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := NewLoader(path).Load()
	if err != nil {
		t.Fatal(err)
	}
	sch := c.Endpoints[0].Responses["200"]
	if sch == nil || sch.Properties["a"] == nil {
		t.Fatalf("%+v", sch)
	}
}

func TestLoadBytesRejectsUnsupportedVersions(t *testing.T) {
	badSpecs := []string{
		"openapi: banana\npaths: {}\n",
		"openapi: \"4.0.0\"\npaths: {}\n",
		"openapi: \"3.2.0\"\npaths: {}\n",
		"swagger: \"1.2\"\npaths: {}\n",
		"openapi: \"2.0\"\npaths: {}\n",
		"openapi: 3.0.3\npaths: []\n",
	}
	for _, s := range badSpecs {
		if _, err := LoadBytes([]byte(s), false); err == nil {
			t.Fatalf("expected error for unsupported version spec:\n%s", s)
		}
	}
	goodSpecs := []string{
		"openapi: 3.0.3\npaths: {}\n",
		"openapi: 3.1.0\npaths: {}\n",
		"swagger: \"2.0\"\npaths: {}\n",
	}
	for _, s := range goodSpecs {
		if _, err := LoadBytes([]byte(s), false); err != nil {
			t.Fatalf("unexpected error for valid spec %q: %v", s, err)
		}
	}
}

func TestLoaderSniffsExtensionlessSpec(t *testing.T) {
	dir := t.TempDir()
	yamlPath := filepath.Join(dir, "spec-yaml")
	if err := os.WriteFile(yamlPath, []byte("openapi: 3.0.3\npaths:\n  /ok:\n    get:\n      responses:\n        '200':\n          description: OK\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := NewLoader(yamlPath).Load()
	if err != nil || len(c.Endpoints) != 1 {
		t.Fatalf("yaml extensionless failed: err=%v eps=%v", err, c)
	}
	jsonPath := filepath.Join(dir, "spec-json")
	if err := os.WriteFile(jsonPath, []byte(`{"openapi":"3.0.3","paths":{"/ok":{"get":{"responses":{"200":{"description":"OK"}}}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c2, err := NewLoader(jsonPath).Load()
	if err != nil || len(c2.Endpoints) != 1 {
		t.Fatalf("json extensionless failed: err=%v eps=%v", err, c2)
	}
}
