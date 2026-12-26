package diff

import (
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestTypedDictionariesAndUnions(t *testing.T) {
	contract := func(value string) *ir.Contract {
		dict := &ir.Schema{Type: "object", AdditionalProperties: &ir.Schema{Type: "array", Items: &ir.Schema{Type: value}}}
		return &ir.Contract{Endpoints: []ir.Endpoint{{Method: "POST", Path: "/m", RequestBody: dict,
			Parameters: []ir.Parameter{{In: "query", Name: "filter", Schema: dict}}, Responses: map[string]*ir.Schema{"200": dict}}}}
	}
	r := Compare(contract("integer"), contract("string"))
	if r.BreakingCount != 1 || len(r.Endpoints[0].Items) != 3 {
		t.Fatalf("dict drift: %+v", r)
	}
	want := map[string]bool{"requestBody.*[]": true, "response.200.*[]": true, "query.filter.*[]": true}
	for _, item := range r.Endpoints[0].Items {
		if !want[item.Path] || item.ChangeType != ChangeTypeTypeChanged {
			t.Errorf("unexpected drift %+v", item)
		}
		delete(want, item.Path)
	}
	number, text := &ir.Schema{Type: "integer"}, &ir.Schema{Type: "string"}
	mixed := ir.Union([]*ir.Schema{number, text})
	if !BodyMatches(mixed, ir.Union([]*ir.Schema{text, number}), true) || BodyMatches(mixed, text, true) || !BodyMatches(mixed, &ir.Schema{Type: "any"}, true) {
		t.Fatal("union order, narrowing or unknown schema mishandled")
	}
}

func TestCompareScopedSkipsUnscannedZombie(t *testing.T) {
	code := &ir.Contract{Endpoints: []ir.Endpoint{
		{Method: "POST", Path: "/a", RequestBody: &ir.Schema{Type: "string"}},
	}}
	doc := &ir.Contract{Endpoints: []ir.Endpoint{
		{Method: "POST", Path: "/a", RequestBody: &ir.Schema{Type: "integer"}},
		{Method: "DELETE", Path: "/zombie-only"},
	}}
	full := Compare(code, doc)
	if full.ZombieCount != 1 {
		t.Fatalf("full zombie=%d", full.ZombieCount)
	}
	scoped := CompareScoped(code, doc)
	if scoped.ZombieCount != 0 {
		t.Fatalf("scoped zombie=%d", scoped.ZombieCount)
	}
	if scoped.BreakingCount == 0 {
		t.Fatalf("expected breaking drift %+v", scoped.Endpoints)
	}
}

func TestCompareZombieAndMissing(t *testing.T) {
	code := &ir.Contract{Endpoints: []ir.Endpoint{
		{Method: "POST", Path: "/a"},
	}}
	doc := &ir.Contract{Endpoints: []ir.Endpoint{
		{Method: "DELETE", Path: "/b"},
	}}
	r := Compare(code, doc)
	if r.ZombieCount != 1 || r.WarningCount != 1 {
		t.Fatalf("zombie=%d warning=%d", r.ZombieCount, r.WarningCount)
	}
}

func TestNilContractsSafe(t *testing.T) {
	r := Compare(nil, nil)
	if r == nil || r.CheckedEndpoints != 0 {
		t.Fatal(r)
	}
}

func TestArrayNilItemsNoPanic(t *testing.T) {
	code := &ir.Schema{Type: "array", Items: nil}
	doc := &ir.Schema{Type: "array", Items: &ir.Schema{Type: "string"}}
	var items []DriftItem
	walkSchema("body", code, doc, true, CompareOptions{}, &items, map[string]bool{})
}

func TestPathParamTypeChangeBreaking(t *testing.T) {
	code := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "GET", Path: "/x/{id}",
		Parameters: []ir.Parameter{{Name: "id", In: "path", Schema: &ir.Schema{Type: "string"}}},
	}}}
	doc := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "GET", Path: "/x/{id}",
		Parameters: []ir.Parameter{{Name: "id", In: "path", Schema: &ir.Schema{Type: "integer"}}},
	}}}
	r := Compare(code, doc)
	if len(r.Endpoints) == 0 || r.Endpoints[0].Items[0].Severity != SeverityBreaking {
		t.Fatalf("%+v", r)
	}
}

func TestParameterIdentityAndArrayItemDrift(t *testing.T) {
	contract := func(header, query, itemType string) *ir.Contract {
		return &ir.Contract{Endpoints: []ir.Endpoint{{
			Method: "GET", Path: "/search",
			Parameters: []ir.Parameter{
				{In: "header", Name: header, Required: true, Schema: &ir.Schema{Type: "string"}},
				{In: "query", Name: query, Schema: &ir.Schema{Type: "array", Items: &ir.Schema{Type: itemType}}},
			},
		}}}
	}
	doc := contract("X-Trace", "ids", "integer")
	code := contract("x-trace", "ids", "integer")
	if r := Compare(code, doc); r.DriftedEndpoints != 0 {
		t.Errorf("header case caused false drift: %+v", r.Endpoints)
	}
	if r := Compare(contract("X-Trace", "IDs", "integer"), doc); r.WarningCount != 1 {
		t.Errorf("query parameter names must remain case-sensitive: %+v", r.Endpoints)
	}
	if r := Compare(contract("X-Trace", "ids", "string"), doc); r.BreakingCount != 1 ||
		len(r.Endpoints[0].Items) != 1 || r.Endpoints[0].Items[0].Path != "query.ids[]" {
		t.Errorf("missed breaking array item change: %+v", r.Endpoints)
	}
}

func TestIntegerFormatCompatible(t *testing.T) {
	code := &ir.Schema{Type: "integer", Format: "int32"}
	doc := &ir.Schema{Type: "integer"}
	var items []DriftItem
	walkSchema("f", code, doc, false, CompareOptions{}, &items, map[string]bool{})
	if len(items) != 0 {
		t.Fatalf("%+v", items)
	}
	if !schemaTypesLooselyEqual(code, doc) {
		t.Fatal("expected compatible integer formats")
	}
}

func TestObjectVsStringBreaking(t *testing.T) {
	code := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{}}
	doc := &ir.Schema{Type: "string"}
	var items []DriftItem
	walkSchema("f", code, doc, false, CompareOptions{}, &items, map[string]bool{})
	if len(items) != 1 || items[0].ChangeType != ChangeTypeTypeChanged {
		t.Fatalf("%+v", items)
	}
}

func TestFormatChangeReported(t *testing.T) {
	code := &ir.Schema{Type: "string", Format: "uuid"}
	doc := &ir.Schema{Type: "string", Format: "date-time"}
	var items []DriftItem
	walkSchema("f", code, doc, false, CompareOptions{}, &items, map[string]bool{})
	if len(items) != 1 || items[0].ChangeType != ChangeTypeTypeChanged {
		t.Fatalf("%+v", items)
	}
}

func TestRequestOptionalToRequiredBreaking(t *testing.T) {
	var items []DriftItem
	items = append(items, compareFieldRequired("requestBody.x", true, false, true)...)
	if len(items) != 1 || items[0].Severity != SeverityBreaking {
		t.Fatalf("%+v", items)
	}
}
