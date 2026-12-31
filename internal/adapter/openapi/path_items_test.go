package openapi

import (
	"reflect"
	"strings"
	"testing"
)

func TestLocalPathItemEquivalentToInline(t *testing.T) {
	const spec = `{
		"openapi":"3.1.0",
		"paths":{"/items/{id}":ITEM},
		"components":{
			"pathItems":{
				"Items":{"$ref":"#/components/pathItems/Foo~1Bar~0"},
				"Foo/Bar~":BASE
			},
			"parameters":{"Id":{"$ref":"#/components/parameters/Key"},"Key":{"name":"id","in":"path","required":true,"schema":{"type":"integer"}}},
			"responses":{"Result":{"$ref":"#/components/responses/Payload"},"Payload":{"description":"ok","content":{"application/json":{"schema":{"type":"string"}}}}}
		}
	}`
	const base = `{"parameters":[{"$ref":"#/components/parameters/Id"}],"get":{"responses":{"200":{"$ref":"#/components/responses/Result"}}}}`
	for _, asJSON := range []bool{true, false} {
		load := func(item string) []byte { return []byte(strings.NewReplacer("BASE", base, "ITEM", item).Replace(spec)) }
		inline, err := LoadBytes(load(base), asJSON)
		if err != nil {
			t.Fatal(err)
		}
		c, err := LoadBytes(load(`{"$ref":"#/components/pathItems/Items"}`), asJSON)
		if err != nil || !reflect.DeepEqual(c, inline) || len(c.Endpoints) != 1 {
			t.Fatalf("ref=%+v inline=%+v err=%v", c, inline, err)
		}
		ep := c.Endpoints[0]
		if len(ep.Parameters) != 1 || ep.Parameters[0].Name != "id" || ep.Parameters[0].Schema.Type != "integer" || ep.Responses["200"].Type != "string" {
			t.Fatalf("endpoint: %+v", ep)
		}
		extended, err := LoadBytes(load(`{"$ref":"#/components/pathItems/Items","post":{"responses":{"201":{"description":"created"}}}}`), asJSON)
		if err != nil || len(extended.Endpoints) != 2 {
			t.Fatalf("sibling operation: %+v %v", extended, err)
		}
	}
}

func TestPathItemReferenceErrors(t *testing.T) {
	for _, ref := range []string{"#/components/pathItems/Missing", "#/paths/~1loop"} {
		doc := `{"openapi":"3.1.0","paths":{"/loop":{"$ref":"` + ref + `"}}}`
		if _, err := LoadBytes([]byte(doc), true); err == nil || !strings.Contains(err.Error(), "/loop") {
			t.Errorf("ref %s: %v", ref, err)
		}
	}
}
