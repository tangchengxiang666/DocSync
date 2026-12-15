package diff

import (
	"testing"

	"github.com/docsync/docsync/internal/ir"
)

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
	walkSchema("body", code, doc, true, &items, map[string]bool{})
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

func TestIntegerFormatCompatible(t *testing.T) {
	code := &ir.Schema{Type: "integer", Format: "int32"}
	doc := &ir.Schema{Type: "integer"}
	var items []DriftItem
	walkSchema("f", code, doc, false, &items, map[string]bool{})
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
	walkSchema("f", code, doc, false, &items, map[string]bool{})
	if len(items) != 1 || items[0].ChangeType != ChangeTypeTypeChanged {
		t.Fatalf("%+v", items)
	}
}

func TestFormatChangeReported(t *testing.T) {
	code := &ir.Schema{Type: "string", Format: "uuid"}
	doc := &ir.Schema{Type: "string", Format: "date-time"}
	var items []DriftItem
	walkSchema("f", code, doc, false, &items, map[string]bool{})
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