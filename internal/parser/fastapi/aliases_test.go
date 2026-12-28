package fastapi

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/patch"
)

func pyProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func exportedRoutes(t *testing.T, dir string) map[string]ir.Endpoint {
	t.Helper()
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	data, _, err := patch.Export(c, patch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi.LoadBytes(data, true)
	if err != nil {
		t.Fatal(err)
	}
	if result := diff.Compare(c, spec); result.DriftedEndpoints != 0 {
		t.Fatalf("round trip: %+v", result.Endpoints)
	}
	routes := map[string]ir.Endpoint{}
	for _, ep := range spec.Endpoints {
		routes[ep.Path] = ep
	}
	return routes
}

func TestDirectionalAliases(t *testing.T) {
	dir := pyProject(t, map[string]string{"models.py": `
from pydantic.alias_generators import to_camel as camel
class Base(BaseModel):
    model_config = ConfigDict(
        alias_generator=camel,
    )
    user_name: str
    fixed_name: str = Field(alias="literal")

class Child(Base):
    created_at: int
    input_key: str = Field(validation_alias="readKey")
    output_key: str = Field(serialization_alias="writeKey")
    owner_name: Annotated[str, Field(validation_alias="ownerIn", serialization_alias="ownerOut")]
    override_id: int = Field(alias="ignored", alias_priority=1)

class Envelope(BaseModel):
    children: list[Child]
    lookup: dict[str, Child]

class Plain(BaseModel):
    full_name: str = Field(serialization_alias="fullName")
    val_alias: int = Field(validation_alias="valAlias")
`, "main.py": `
from models import Envelope, Plain
@app.post("/envelope", response_model=Envelope)
def submit(data: Envelope): pass
@app.post("/plain", response_model=Plain)
def copy(data: Plain): pass
`})
	routes := exportedRoutes(t, dir)
	check := func(s *ir.Schema, keys ...string) {
		t.Helper()
		if s == nil {
			t.Fatal("missing schema")
		}
		got := slices.Sorted(maps.Keys(s.Properties))
		slices.Sort(keys)
		if !slices.Equal(got, keys) {
			t.Errorf("got %v, want %v", got, keys)
		}
	}
	plain := routes["/plain"]
	check(plain.RequestBody, "full_name", "valAlias")
	check(plain.Responses["200"], "fullName", "val_alias")
	env := routes["/envelope"]
	for _, tc := range []struct {
		schema *ir.Schema
		keys   []string
	}{
		{env.RequestBody, []string{"userName", "literal", "createdAt", "readKey", "outputKey", "ownerIn", "overrideId"}},
		{env.Responses["200"], []string{"userName", "literal", "createdAt", "inputKey", "writeKey", "ownerOut", "overrideId"}},
	} {
		check(tc.schema, "children", "lookup")
		check(tc.schema.Properties["children"].Items, tc.keys...)
		check(tc.schema.Properties["lookup"].AdditionalProperties, tc.keys...)
	}
}

func TestDependencyModelDefaults(t *testing.T) {
	dir := pyProject(t, map[string]string{"base.py": `
class PageBase(BaseModel):
    page: int = 1
    size: int = Field(default=20, ge=1)
`, "models.py": `
from base import PageBase
class Paging(PageBase):
    q: str
    active: bool = False
    offset: int = Field(0)
    text: str = ""
    mode: str = "1"
    dynamic: str = Field(default_factory=make_string)
class Search(BaseModel):
    model_config = ConfigDict(alias_generator=to_camel)
    search_for: str
    sort_by: str = Field(default="name", alias="sort")
    direction: str = Field(validation_alias="dir", default="asc")
`, "main.py": `
from models import Paging as Page, Search
@app.get("/plain")
def plain(p: Page = Depends()): pass
@app.get("/annotated")
def annotated(p: Annotated[Page, Depends()]): pass
@app.get("/explicit")
def explicit(p = Depends(Page)): pass
@app.get("/query")
def query(p: Annotated[Search, Query()]): pass
@app.get("/dep")
def dep(p: Search = Depends()): pass
`})
	routes := exportedRoutes(t, dir)
	for _, path := range []string{"/plain", "/annotated", "/explicit", "/dep", "/query"} {
		ep := routes[path]
		if ep.RequestBody != nil {
			t.Errorf("%s has unexpected body", path)
		}
		defaults := map[string]any{}
		for _, p := range ep.Parameters {
			if p.In != "query" || p.Required != (p.Name == "q" || p.Name == "searchFor") || p.Schema == nil {
				t.Fatalf("%s parameter: %+v", path, p)
			}
			defaults[p.Name] = p.Schema.Default
		}
		want := map[string]any{"page": float64(1), "size": float64(20), "offset": float64(0), "q": nil, "active": false, "text": "", "mode": "1", "dynamic": nil}
		if path == "/dep" || path == "/query" {
			key := "direction"
			if path == "/query" {
				key = "dir"
			}
			want = map[string]any{"searchFor": nil, "sort": "name", key: "asc"}
		}
		if !reflect.DeepEqual(defaults, want) || len(ep.Parameters) != len(want) {
			t.Errorf("%s: got %#v want %#v", path, defaults, want)
		}
	}
	c, err := New().ParseChanged(dir, []string{"base.py"})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, ep := range c.Endpoints {
		paths = append(paths, ep.Path)
	}
	if !slices.Equal(paths, []string{"/annotated", "/explicit", "/plain"}) {
		t.Errorf("affected: %v", paths)
	}
}
