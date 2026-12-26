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
			Parameters:  []ir.Parameter{{Name: "q", In: "query", Required: true}},
			RequestBody: body, Responses: map[string]*ir.Schema{"200": arr},
		},
		{Method: "GET", Path: "/social/report/{id}"},
		{
			Method: "POST", Path: "/social/report/export",
			RequestBody: anySch,
			Responses:   map[string]*ir.Schema{"200": nil},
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

func TestGenerateAllDriftOnlyPatchesMatchedMethod(t *testing.T) {
	code := &ir.Contract{Endpoints: []ir.Endpoint{
		{Method: "ALL", Path: "/echo", Parameters: []ir.Parameter{{In: "query", Name: "q", Schema: &ir.Schema{Type: "string"}}}},
		{Method: "GET", Path: "/echo"},
	}}
	orig := []byte(`{"openapi":"3.0.3","paths":{"/echo":{"get":{"summary":"read"},"delete":{"summary":"delete"}}}}`)
	doc, err := openapi.LoadBytes(orig, true)
	if err != nil {
		t.Fatal(err)
	}
	report := diff.Compare(code, doc)
	if report.DriftedEndpoints != 1 || report.Endpoints[0].Method != "DELETE" {
		t.Fatalf("unexpected drift: %+v", report)
	}
	b, sum, err := Generate(code, report, Options{ExistingDoc: doc, Endpoints: []string{"DELETE /echo"}})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Count != 1 || sum.Endpoints[0] != "DELETE /echo" {
		t.Fatalf("missing concrete method in patch: %+v", sum)
	}
	merged, err := MergeSpecBytes(orig, true, b)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := openapi.LoadBytes(merged, true)
	if err != nil {
		t.Fatal(err)
	}
	if r := diff.Compare(code, updated); len(updated.Endpoints) != 2 || r.DriftedEndpoints != 0 {
		t.Fatalf("unexpected operations or residual drift: %s, %+v", merged, r)
	}
}

func TestWildcardKeepsDocumentPlaceholderNames(t *testing.T) {
	code := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "ALL", Path: "/users/{id}",
		Parameters: []ir.Parameter{{In: "path", Name: "id", Required: true, Schema: &ir.Schema{Type: "string"}}},
	}}}
	doc := &ir.Contract{Endpoints: []ir.Endpoint{{Method: "PUT", Path: "/users/{userId}"}}}
	b, _, err := Generate(code, diff.Compare(code, doc), Options{ExistingDoc: doc})
	if err != nil {
		t.Fatal(err)
	}
	patch, err := openapi.LoadBytes(b, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(patch.Endpoints) != 1 || patch.Endpoints[0].Path != "/users/{userId}" ||
		len(patch.Endpoints[0].Parameters) != 1 || patch.Endpoints[0].Parameters[0].Name != "userId" ||
		code.Endpoints[0].Parameters[0].Name != "id" {
		t.Fatalf("invalid template or mutated input: %s", b)
	}
}

func TestPatchHeaderOverridePreservesDescription(t *testing.T) {
	spec := []byte(`{"openapi":"3.0.3","paths":{"/reports":{
		"parameters":[{"in":"header","name":"X-Tenant","description":"default","schema":{"type":"string"}}],
		"get":{"parameters":[{"in":"header","name":"x-tenant","description":"tenant id","schema":{"type":"string"}}]}
	}}}`)
	doc, err := openapi.LoadBytes(spec, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Endpoints[0].Parameters) != 1 {
		t.Fatalf("expected one overridden header, got %+v", doc.Endpoints[0].Parameters)
	}
	code := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "GET", Path: "/reports",
		Parameters: []ir.Parameter{{In: "header", Name: "X-Tenant", Required: true, Schema: &ir.Schema{Type: "string"}}},
	}}}
	b, _, err := Generate(code, diff.Compare(code, doc), Options{ExistingDoc: doc})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "tenant id") || strings.Contains(string(b), "default") {
		t.Fatalf("lost operation header description: %s", b)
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

func TestExportBodyRequiredFlag(t *testing.T) {
	for _, v := range []bool{true, false} {
		code := sampleCode()
		code.Endpoints[0].RequestBodyRequired = &v
		doc, _, err := ExportDocument(code, Options{})
		if err != nil {
			t.Fatal(err)
		}
		item := doc["paths"].(map[string]any)["/social/report/page"].(map[string]any)
		body := item["post"].(map[string]any)["requestBody"].(map[string]any)
		if body["required"] != v {
			t.Errorf("expected required %v, got %v", v, body["required"])
		}
	}
}

func TestExportWildcardAndBodylessResponse(t *testing.T) {
	code := &ir.Contract{Endpoints: []ir.Endpoint{
		{Path: "/foo", Method: "ALL", Summary: "wildcard", Responses: map[string]*ir.Schema{"204": nil}},
		{Path: "/foo", Method: "GET", Summary: "specific"},
	}}
	for _, filter := range [][]string{nil, {"PATCH /foo"}, {"ALL /foo"}} {
		doc, sum, err := ExportDocument(code, Options{Endpoints: filter})
		if err != nil {
			t.Fatal(err)
		}
		item := doc["paths"].(map[string]any)["/foo"].(map[string]any)
		n := 8
		if len(filter) > 0 && filter[0] == "PATCH /foo" {
			n = 1
		}
		if len(item) != n || sum.Count != n || n == 8 && (item["trace"] == nil || item["get"].(map[string]any)["summary"] != "specific") {
			t.Errorf("bad selection %v: %+v", filter, item)
		}
		if patch, ok := item["patch"].(map[string]any); ok {
			responses := patch["responses"].(map[string]any)
			if len(responses) != 1 || responses["204"] == nil || responses["204"].(map[string]any)["content"] != nil {
				t.Errorf("responses: %v", responses)
			}
		}
	}
}
