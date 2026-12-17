package patch

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func sampleCode() *ir.Contract {
	child := &ir.Schema{Type: "string", Required: true}
	nested := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{"child": child}}
	body := &ir.Schema{Type: "object", Properties: map[string]*ir.Schema{"nested": nested}}
	arr := &ir.Schema{Type: "array", Items: nil}
	anySch := &ir.Schema{Type: "any"}
	return &ir.Contract{Endpoints: []ir.Endpoint{
		{
			Method: "POST", Path: "/social/report/page",
			Parameters: []ir.Parameter{{Name: "q", In: "query", Required: true}},
			RequestBody: body, Responses: map[string]*ir.Schema{"200": arr},
		},
		{Method: "GET", Path: "/social/report/{id}"},
		{
			Method: "POST", Path: "/social/report/export",
			RequestBody: anySch,
			Responses: map[string]*ir.Schema{"200": nil},
		},
	}}
}

func sampleReport() *diff.Report {
	return &diff.Report{Endpoints: []diff.EndpointDrift{
		{Method: "POST", Path: "/social/report/page", Severity: diff.SeverityBreaking, Items: []diff.DriftItem{
			{Severity: diff.SeverityBreaking, ChangeType: diff.ChangeTypeTypeChanged, Path: "requestBody", Message: "drift"},
		}},
		{Method: "DELETE", Path: "/social/report/legacy", Severity: diff.SeverityZombie},
		{Method: "POST", Path: "/social/report/export", Severity: diff.SeverityWarning, Items: []diff.DriftItem{
			{Severity: diff.SeverityWarning, ChangeType: diff.ChangeTypeMissingInDoc, Path: "endpoint", Message: "missing"},
		}},
	}}
}

func TestGenerateMarkZombiesDeprecated(t *testing.T) {
	b, sum, err := Generate(sampleCode(), sampleReport(), Options{MarkZombiesDeprecated: true})
	if err != nil {
		t.Fatal(err)
	}
	if sum.DeprecatedZombies != 1 {
		t.Fatalf("deprecated=%d endpoints=%v", sum.DeprecatedZombies, sum.Endpoints)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	legacy, _ := doc["paths"].(map[string]any)["/social/report/legacy"].(map[string]any)["delete"].(map[string]any)
	if legacy == nil || legacy["deprecated"] != true {
		t.Fatalf("missing deprecated zombie op: %v", legacy)
	}
}

func TestGenerateExcludesUnchangedAndZombie(t *testing.T) {
	b, sum, err := Generate(sampleCode(), sampleReport(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range sum.Endpoints {
		if ep == "GET /social/report/{id}" {
			t.Fatalf("unchanged endpoint included: %v", sum.Endpoints)
		}
		if strings.Contains(ep, "legacy") {
			t.Fatalf("zombie included")
		}
	}
	if sum.Count != 2 {
		t.Fatalf("count=%d endpoints=%v", sum.Count, sum.Endpoints)
	}
	contract, err := openapi.LoadBytes(b, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(contract.Endpoints) == 0 {
		t.Fatal("expected endpoints after reload")
	}
}

func TestGenerateEndpointFilter(t *testing.T) {
	_, sum, err := Generate(sampleCode(), sampleReport(), Options{Endpoints: []string{"post /social/report/page"}})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Count != 1 || sum.Endpoints[0] != "POST /social/report/page" {
		t.Fatalf("%+v", sum)
	}
}

func TestSchemaRoundTripNestedAnyArray(t *testing.T) {
	code := sampleCode()
	report := &diff.Report{Endpoints: []diff.EndpointDrift{
		{Method: "POST", Path: "/social/report/page", Severity: diff.SeverityBreaking, Items: []diff.DriftItem{{Path: "x", Message: "y"}}},
		{Method: "POST", Path: "/social/report/export", Severity: diff.SeverityWarning, Items: []diff.DriftItem{{Path: "endpoint", Message: "m"}}},
	}}
	b, _, err := Generate(code, report, Options{Format: "json"})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	page, _ := doc["paths"].(map[string]any)["/social/report/page"].(map[string]any)["post"].(map[string]any)
	params, _ := page["parameters"].([]any)
	if len(params) == 0 {
		t.Fatal("missing parameters")
	}
	pm, _ := params[0].(map[string]any)
	if pm["schema"] == nil {
		t.Fatal("param schema default missing")
	}
	resp, _ := page["responses"].(map[string]any)
	if resp["200"] == nil {
		t.Fatal("missing 200 response")
	}
	c, err := openapi.LoadBytes(b, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range c.Endpoints {
		if ep.Path == "/social/report/page" && ep.RequestBody == nil {
			t.Fatal("lost request body")
		}
	}
}

func TestExportAllAndFilter(t *testing.T) {
	code := sampleCode()
	b, sum, err := Export(code, Options{Format: "json"})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Count != len(code.Endpoints) {
		t.Fatalf("count=%d want %d", sum.Count, len(code.Endpoints))
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	paths, _ := doc["paths"].(map[string]any)
	if len(paths) == 0 {
		t.Fatal("expected paths in export")
	}
	_, sum2, err := Export(code, Options{Format: "json", Endpoints: []string{"GET /social/report/{id}"}})
	if err != nil {
		t.Fatal(err)
	}
	if sum2.Count != 1 {
		t.Fatalf("filter count=%d", sum2.Count)
	}
}