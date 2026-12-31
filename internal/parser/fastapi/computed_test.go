package fastapi

import (
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"gopkg.in/yaml.v3"
)

// Start from a document independent of the exporter. A round trip by itself
// cannot detect a parser and a patch generator losing the same property.
func TestComputedFieldSurvivesUnrelatedPatch(t *testing.T) {
	dir := pyProject(t, map[string]string{"main.py": `class Product(BaseModel):
    price: int
    internal: str = Field(default="x", exclude=True)
    @computed_field
    @property
    def full_label(self) -> str:
        return str(self.price)
@app.get("/products", response_model=Product)
def get_product():
    pass
`})
	code, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	const original = `{"openapi":"3.1.0","paths":{"/products":{"get":{"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{
	"type":"object","required":["price","full_label"],"properties":{"price":{"type":"string"},"full_label":{"type":"string","readOnly":true}}
	}}}}}}}}}`
	for _, isJSON := range []bool{true, false} {
		data := []byte(original)
		if !isJSON {
			var doc map[string]any
			if err := yaml.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			data, err = yaml.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
		}
		spec, err := openapi.LoadBytes(data, isJSON)
		if err != nil {
			t.Fatal(err)
		}
		report := diff.Compare(code, spec)
		if report.DriftedEndpoints != 1 || len(report.Endpoints[0].Items) != 1 {
			t.Fatalf("expected only price drift: %+v", report.Endpoints)
		}
		delta, _, err := patch.Generate(code, report, patch.Options{ExistingDoc: spec})
		if err != nil {
			t.Fatal(err)
		}
		data, err = patch.MergeSpecBytes(data, isJSON, delta)
		if err != nil {
			t.Fatal(err)
		}
		spec, err = openapi.LoadBytes(data, isJSON)
		if err != nil {
			t.Fatal(err)
		}
		props := spec.Endpoints[0].Responses["200"].Properties
		label := props["full_label"]
		if label == nil || label.Type != "string" || !label.Required || !label.ReadOnly || props["price"].Type != "integer" || diff.Compare(code, spec).DriftedEndpoints != 0 {
			t.Fatalf("lost computed field or failed to repair price: %s", data)
		}
	}
}

func TestExcludedFieldAloneSplitsInputAndOutput(t *testing.T) {
	dir := pyProject(t, map[string]string{"main.py": `class Product(BaseModel):
    name: str
    internal: str = Field(default="x", exclude=True)
@app.post("/products", response_model=Product)
def create(item: Product):
    return item
@app.get("/products/all", response_model=list[Product])
def list_products():
    return []
`})
	routes := exportedRoutes(t, dir)
	create := routes["/products"]
	field := create.RequestBody.Properties["internal"]
	if field == nil || field.Required || field.Default != "x" {
		t.Fatalf("excluded field missing from input or lost default: %+v", field)
	}
	for _, out := range []*ir.Schema{create.Responses["200"], routes["/products/all"].Responses["200"].Items} {
		if out == nil || len(out.Properties) != 1 || out.Properties["name"] == nil {
			t.Fatalf("unexpected output: %+v", out)
		}
	}
}

func TestComputedFieldsOnlyInResponses(t *testing.T) {
	dir := pyProject(t, map[string]string{
		"models.py": `from pydantic import BaseModel, computed_field as calculated
from pydantic.alias_generators import to_camel
class Label(BaseModel):
    text: str
class Base(BaseModel):
    model_config = ConfigDict(alias_generator=to_camel)
    name: str
    secret: str = Field(exclude=True)
    @calculated
    @property
    def full_label(self) -> str:
        return self.name
    @property
    def ignored(self) -> int: return 1
class Product(Base):
    price: int
    @pydantic.computed_field(
        alias="tag",
        return_type=Label,
    )
    @cached_property
    def display(self):
        return Label(text=self.name)
    @calculated
    def related(
        self,
    ) -> list[Label]:
        return []
class Box(BaseModel):
    product: Product
`,
		"main.py": `from models import Product, Box, Base
@app.post("/test", response_model=Box)
def create(box: Box):
    return box
@app.get("/query")
def search(filters: Annotated[Base, Query()]):
    pass
@app.get("/depends")
def depends(filters: Base = Depends()):
    pass
`,
	})
	paths := exportedRoutes(t, dir)
	ep := paths["/test"]
	in, out := ep.RequestBody.Properties["product"], ep.Responses["200"].Properties["product"]
	if in == nil || in.Properties["secret"] == nil || len(in.Properties) != 3 {
		t.Fatalf("unexpected input: %+v", in)
	}
	if out == nil || len(out.Properties) != 5 || out.Properties["secret"] != nil || out.Properties["ignored"] != nil {
		t.Fatalf("unexpected output: %+v", out)
	}
	for name, typ := range map[string]string{"fullLabel": "string", "tag": "object", "related": "array"} {
		f := out.Properties[name]
		if f == nil || f.Type != typ || !f.ReadOnly || !f.Required || in.Properties[name] != nil {
			t.Fatalf("computed field %s: %+v", name, f)
		}
	}
	for _, label := range []*ir.Schema{out.Properties["tag"], out.Properties["related"].Items} {
		if label == nil || label.Properties["text"] == nil {
			t.Fatalf("lost nested schema: %+v", label)
		}
	}
	for _, path := range []string{"/query", "/depends"} {
		params := paths[path].Parameters
		if len(params) != 2 {
			t.Errorf("%s: %+v", path, params)
		}
		for _, p := range params {
			if p.Name != "name" && p.Name != "secret" {
				t.Errorf("unexpected parameter: %+v", p)
			}
		}
	}
}
