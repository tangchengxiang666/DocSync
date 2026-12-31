package runner_test

import (
	"bytes"
	"maps"
	"slices"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"gopkg.in/yaml.v3"
)

func TestFastAPITextResponseMedia(t *testing.T) {
	code := scanFixture(t, "fastapi", map[string]string{"app.py": `
from fastapi.responses import PlainTextResponse
from starlette.responses import HTMLResponse as Page
@app.get("/health", response_class=PlainTextResponse)
def health(): return "OK"
@app.api_route("/page", methods=["GET"], status_code=202, response_class=Page)
def page() -> str: return "<b>OK</b>"
@app.get("/other")
def other() -> str: return "json"
@app.delete("/gone", status_code=204, response_class=PlainTextResponse)
def gone(): pass
`})
	data, _, err := patch.Export(code, patch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // Loading and re-exporting must retain the selected media type.
		loaded, err := openapi.LoadBytes(data, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ path, status, media string }{
			{"/health", "200", "text/plain"}, {"/page", "202", "text/html"}, {"/other", "200", ""},
		} {
			ep := operation(t, loaded, "GET", tc.path)
			assertStatus(t, ep, tc.status)
			if s := ep.Responses[tc.status]; s == nil || s.Type != "string" || ep.ResponseContentTypes[tc.status] != tc.media {
				t.Fatalf("%s: schema %+v media %v", tc.path, s, ep.ResponseContentTypes)
			}
		}
		empty := operation(t, loaded, "DELETE", "/gone")
		assertStatus(t, empty, "204")
		if empty.Responses["204"] != nil || len(empty.ResponseContentTypes) != 0 {
			t.Fatalf("bodyless response gained content: %+v", empty)
		}
		data, _, err = patch.Export(loaded, patch.Options{})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestFlaskRequestMethodBranches(t *testing.T) {
	c := scanFixture(t, "flask", map[string]string{"app.py": `
@app.route("/profile", methods=["GET","PUT","PATCH","DELETE"])
def profile():
    if request.method in ("PUT", "PATCH"):
        title = request.form.get("title")
        if request.method == 'PATCH': return {"partial": True}, 202
        return jsonify(updated=True)
    elif "DELETE" == request.method:
        return "", 204
    else:
        return jsonify(name="Ann", age=42)

def guard():
    if request.method != "GET":
        return {"saved": True}
    if request.args.get("preview"):
        return {"preview": True}
    return {"name": "Ann"}
app.add_url_rule("/guard", view_func=guard, methods=["GET", "POST"])
`})
	for _, tc := range []struct {
		method, path, status string
		fields               []string
		form                 bool
	}{
		{"GET", "/profile", "200", []string{"age", "name"}, false},
		{"PUT", "/profile", "200", []string{"updated"}, true},
		{"PATCH", "/profile", "202", []string{"partial"}, true},
		{"DELETE", "/profile", "204", nil, false},
		{"GET", "/guard", "200", []string{"name", "preview"}, false},
		{"POST", "/guard", "200", []string{"saved"}, false},
	} {
		ep := operation(t, c, tc.method, tc.path)
		assertStatus(t, ep, tc.status)
		var fields []string
		if s := ep.Responses[tc.status]; s != nil {
			fields = slices.Sorted(maps.Keys(s.Properties))
		}
		if !slices.Equal(fields, tc.fields) || (ep.RequestBody != nil) != tc.form {
			t.Errorf("%s %s: fields %v, body %+v", tc.method, tc.path, fields, ep.RequestBody)
		}
	}
	assertParams(t, operation(t, c, "GET", "/guard"), "query.preview")
	assertParams(t, operation(t, c, "POST", "/guard"))
}

func TestASPNetJSONIgnoreScope(t *testing.T) {
	c := scanFixture(t, "aspnet", map[string]string{"Products.cs": `
public record Child([property: JsonIgnore] string Hidden, string Visible);
public class Product {
    [JsonIgnore] public string Secret {get;set;}
    [System.Text.Json.Serialization.JsonIgnoreAttribute(Condition = JsonIgnoreCondition.Always)]
    public string NeverExposed {get;set;}
    [JsonPropertyName("label"), JsonIgnore(Condition=JsonIgnoreCondition.Never)]
    public string Name {get;set;}
    [JsonIgnore(Condition=JsonIgnoreCondition.WhenWritingNull)] public string Note {get;set;}
    [JsonIgnore(Condition=JsonIgnoreCondition.WhenWritingDefault)] public int Count {get;set;}
    [JsonPropertyName("JsonIgnore")] public string Alias {get;set;}
    public Child Item {get;set;}
}
[ApiController]
[Route("products")]
public class ProductsController : ControllerBase {
    [HttpPost] public ActionResult<Product> Post([FromBody] Product p) => Ok(p);
    [HttpGet] public IActionResult Search([FromQuery] Product query) => Ok();
}
`})
	ep := operation(t, c, "POST", "/products")
	for _, s := range []*ir.Schema{ep.RequestBody, ep.Responses["200"]} {
		if s == nil || !slices.Equal(slices.Sorted(maps.Keys(s.Properties)), []string{"JsonIgnore", "count", "item", "label", "note"}) {
			t.Fatalf("unexpected JSON fields: %+v", s)
		}
		if item := s.Properties["item"]; len(item.Properties) != 1 || item.Properties["visible"] == nil {
			t.Fatalf("nested record: %+v", item)
		}
	}
	query := operation(t, c, "GET", "/products")
	if !slices.ContainsFunc(query.Parameters, func(p ir.Parameter) bool { return p.Name == "Secret" && p.In == "query" }) {
		t.Fatalf("JSON ignore leaked into query binding: %+v", query.Parameters)
	}
}

// Use a hand-written spec so the parser and generator cannot mask each
// other's errors. Force a real write as well as checking a clean contract.
func TestTextResponsePatch(t *testing.T) {
	code := scanFixture(t, "fastapi", map[string]string{"app.py": `
@app.get("/health", response_class=PlainTextResponse)
def health(): return "OK"
`})
	const original = `{"openapi":"3.1.0","paths":{"/health":{"get":{"responses":{"200":{"description":"OK","content":{"text/plain":{"schema":{"type":"object"}}}}}}}}}`
	for _, isJSON := range []bool{true, false} {
		data := []byte(original)
		if !isJSON {
			var raw map[string]any
			if err := yaml.Unmarshal(data, &raw); err != nil {
				t.Fatal(err)
			}
			var err error
			if data, err = yaml.Marshal(raw); err != nil {
				t.Fatal(err)
			}
		}
		spec, err := openapi.LoadBytes(data, isJSON)
		if err != nil {
			t.Fatal(err)
		}
		delta, summary, err := patch.Generate(code, diff.Compare(code, spec), patch.Options{ExistingDoc: spec})
		if err != nil || summary.Count != 1 {
			t.Fatalf("expected a single patch: %+v %v", summary, err)
		}
		data, err = patch.MergeSpecBytes(data, isJSON, delta)
		if err != nil || bytes.Contains(data, []byte("application/json")) || !bytes.Contains(data, []byte("text/plain")) {
			t.Fatalf("patched response: %s %v", data, err)
		}
		updated, err := openapi.LoadBytes(data, isJSON)
		if err != nil || diff.Compare(code, updated).DriftedEndpoints != 0 {
			t.Fatalf("patched contract: %s %v", data, err)
		}
	}
}
