package patch

import (
	"reflect"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"gopkg.in/yaml.v3"
)

func TestPatchIsolatesSharedPathItems(t *testing.T) {
	src := []byte(`{
	  "openapi":"3.1.0",
	  "paths":{"/a":{"$ref":"#/components/pathItems/A","summary":"Local"},"/b":{"$ref":"#/components/pathItems/A"}},
	  "components":{"pathItems":{
	    "A":{"$ref":"#/components/pathItems/Base"},
	    "Base":{"get":{"summary":"original","responses":{"200":{"description":"ok"}}},"post":{"summary":"keep","responses":{"201":{"description":"created"}}}}
	  }}
	}`)
	patch := []byte(`{"paths":{"/a":{"get":{"summary":"changed"}}}}`)
	for _, isJSON := range []bool{true, false} {
		original, err := parseSpecMap(src)
		if err != nil {
			t.Fatal(err)
		}
		data := src
		if !isJSON {
			data, err = yaml.Marshal(original)
			if err != nil {
				t.Fatal(err)
			}
		}
		out, err := MergeSpecBytes(data, isJSON, patch)
		if err != nil {
			t.Fatal(err)
		}
		result, err := parseSpecMap(out)
		if err != nil {
			t.Fatal(err)
		}
		paths := result["paths"].(map[string]any)
		item := paths["/a"].(map[string]any)
		if !reflect.DeepEqual(original["components"], result["components"]) ||
			!reflect.DeepEqual(original["paths"].(map[string]any)["/b"], paths["/b"]) ||
			item["$ref"] != nil || item["summary"] != "Local" {
			t.Fatalf("shared component changed: %s", out)
		}
		c, err := openapi.LoadBytes(out, isJSON)
		if err != nil || len(c.Endpoints) != 4 {
			t.Fatalf("reload: %v\n%s", err, out)
		}
		for _, ep := range c.Endpoints {
			want := "original"
			if ep.Method == "POST" {
				want = "keep"
			} else if ep.Path == "/a" {
				want = "changed"
			}
			if ep.Summary != want || len(ep.Responses) != 1 {
				t.Fatalf("lost operation: %+v", ep)
			}
		}
	}
}

func TestPatchRejectsUnresolvablePathItem(t *testing.T) {
	for _, ref := range []string{"#/paths/~1a", "#/components/pathItems/Missing", "other.yaml#/paths/~1a"} {
		doc := []byte(`{"openapi":"3.1.0","paths":{"/a":{"$ref":"` + ref + `"}}}`)
		if out, err := MergeSpecBytes(doc, true, []byte(`{"paths":{"/a":{"get":{"summary":"new"}}}}`)); err == nil || out != nil {
			t.Fatalf("unsafe patch for %s: %s", ref, out)
		}
	}
}
