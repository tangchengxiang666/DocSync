package openapi

import "testing"

func TestLoadBytes_Swagger2(t *testing.T) {
	spec := `{
  "swagger": "2.0",
  "basePath": "/api/v1",
  "paths": {
    "/users/{id}": {
      "post": {
        "summary": "Update user",
        "parameters": [
          {"name": "id", "in": "path", "required": true, "type": "integer", "format": "int64"},
          {"name": "body", "in": "body", "required": true, "schema": {"$ref": "#/definitions/UserReq"}}
        ],
        "responses": {
          "200": {"description": "OK", "schema": {"$ref": "#/definitions/UserResp"}}
        }
      }
    },
    "/upload": {
      "post": {
        "parameters": [
          {"name": "avatar", "in": "formData", "required": true, "type": "file"}
        ],
        "responses": {"200": {"description": "OK"}}
      }
    }
  },
  "definitions": {
    "UserReq": {
      "type": "object",
      "required": ["name"],
      "properties": {"name": {"type": "string", "description": "用户名"}}
    },
    "UserResp": {
      "type": "object",
      "properties": {"id": {"type": "integer", "format": "int64"}}
    }
  }
}`
	c, err := LoadBytes([]byte(spec), true)
	if err != nil {
		t.Fatalf("LoadBytes swagger 2.0 failed: %v", err)
	}
	if len(c.Endpoints) != 2 {
		t.Fatalf("expected 2 endpoints, got %d", len(c.Endpoints))
	}
	for _, ep := range c.Endpoints {
		switch ep.Path {
		case "/api/v1/users/{id}":
			if len(ep.Parameters) != 1 || ep.Parameters[0].Schema == nil || ep.Parameters[0].Schema.Type != "integer" {
				t.Fatalf("unexpected params: %+v", ep.Parameters)
			}
			if ep.RequestBody == nil || ep.RequestBody.Properties["name"] == nil || !ep.RequestBody.Properties["name"].Required {
				t.Fatalf("unexpected requestBody: %+v", ep.RequestBody)
			}
			if ep.Responses["200"] == nil || ep.Responses["200"].Properties["id"] == nil {
				t.Fatalf("unexpected responses: %+v", ep.Responses)
			}
		case "/api/v1/upload":
			if ep.RequestContentType != "multipart/form-data" {
				t.Fatalf("expected multipart/form-data, got %q", ep.RequestContentType)
			}
			if ep.RequestBody == nil || ep.RequestBody.Properties["avatar"] == nil || ep.RequestBody.Properties["avatar"].Format != "binary" {
				t.Fatalf("expected binary avatar, got %+v", ep.RequestBody)
			}
		default:
			t.Fatalf("unexpected path %q", ep.Path)
		}
	}
}

func TestLoadBytes_OpenAPI31(t *testing.T) {
	spec := `{
  "openapi": "3.1.0",
  "info": {"title": "OAS31", "version": "1.0.0"},
  "paths": {
    "/items": {
      "get": {
        "responses": {
          "200": {
            "description": "OK",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "nickname": {"type": ["string", "null"], "description": "昵称"},
                    "note": {"anyOf": [{"type": "string"}, {"type": "null"}], "description": "备注"},
                    "owner": {"$ref": "#/components/schemas/Owner", "description": "归属人"}
                  }
                }
              }
            }
          }
        }
      }
    }
  },
  "components": {
    "schemas": {
      "Owner": {"type": "object", "properties": {"id": {"type": "integer"}}}
    }
  }
}`
	c, err := LoadBytes([]byte(spec), true)
	if err != nil {
		t.Fatalf("LoadBytes OAS 3.1 failed: %v", err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("expected 1 endpoint, got %d", len(c.Endpoints))
	}
	props := c.Endpoints[0].Responses["200"].Properties
	if props["nickname"].Type != "string" || !props["nickname"].Nullable {
		t.Fatalf("expected nullable string for nickname, got %+v", props["nickname"])
	}
	if props["note"].Type != "string" || !props["note"].Nullable || props["note"].Description != "备注" {
		t.Fatalf("expected nullable string with desc for note, got %+v", props["note"])
	}
	if props["owner"].Type != "object" || props["owner"].Description != "归属人" {
		t.Fatalf("expected sibling description on $ref for owner, got %+v", props["owner"])
	}
}

func TestLoadBytes_RejectsNonOpenAPIDocument(t *testing.T) {
	if _, err := LoadBytes([]byte("hello: world\n"), false); err == nil {
		t.Fatal("expected error for non-OpenAPI YAML")
	}
	if _, err := LoadBytes([]byte(`{"hello":"world"}`), true); err == nil {
		t.Fatal("expected error for non-OpenAPI JSON")
	}
	c, err := LoadBytes([]byte("openapi: 3.0.3\ninfo:\n  title: Empty\n  version: 1.0.0\npaths: {}\n"), false)
	if err != nil {
		t.Fatalf("expected valid OpenAPI with empty paths to succeed, got %v", err)
	}
	if len(c.Endpoints) != 0 {
		t.Fatalf("expected 0 endpoints, got %d", len(c.Endpoints))
	}
}
