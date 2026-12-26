package fastapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRouterPrefixAndBody(t *testing.T) {
	dir := t.TempDir()
	body := `
from fastapi import FastAPI, APIRouter
from pydantic import BaseModel, Field

class UserIn(BaseModel):
    name: str
    tag: str = Field(alias="tagList")

app = FastAPI()
router = APIRouter(prefix="/users")
app.include_router(router, prefix="/api/v1")

@router.post("/{user_id}", response_model=UserIn)
def create(user_id: int, payload: UserIn, x_token: str = Header(None)):
    pass
`
	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("eps=%d", len(c.Endpoints))
	}
	ep := c.Endpoints[0]
	if ep.Path != "/api/v1/users/{user_id}" {
		t.Fatalf("path=%s", ep.Path)
	}
	if ep.RequestBody == nil {
		t.Fatal("missing body")
	}
}

func TestParseChangedPy(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "m.py"), []byte(`
from pydantic import BaseModel
class M(BaseModel):
    a: str
`), 0644)
	_ = os.WriteFile(filepath.Join(dir, "r.py"), []byte(`
from fastapi import APIRouter
from m import M
router = APIRouter()
@router.get("/x", response_model=M)
def f():
    pass
`), 0644)
	c, err := New().ParseChanged(dir, []string{filepath.Join(dir, "m.py")})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) == 0 {
		t.Fatal("expected route")
	}
}

func TestListSchemaAndNullable(t *testing.T) {
	dir := t.TempDir()
	body := `
from pydantic import BaseModel
from fastapi import APIRouter, Query

class UserOut(BaseModel):
    id: int

class TagModel(BaseModel):
    tags: list[str]

router = APIRouter()
@router.get("/items", response_model=list[UserOut])
def items():
    pass
@router.get("/tags", response_model=TagModel)
def tags():
    pass
@router.get("/maybe")
def maybe(q: str | None = Query(None)):
    pass
`
	_ = os.WriteFile(filepath.Join(dir, "api.py"), []byte(body), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	var gotItems, gotMaybe bool
	for _, ep := range c.Endpoints {
		switch ep.Path {
		case "/items":
			if ep.Responses["200"].Type != "array" || ep.Responses["200"].Items == nil {
				t.Fatalf("list response=%+v", ep.Responses["200"])
			}
			gotItems = true
		case "/tags":
			if ep.Responses["200"].Properties == nil || ep.Responses["200"].Properties["tags"].Type != "array" {
				t.Fatalf("tags=%+v", ep.Responses["200"].Properties["tags"])
			}
		case "/maybe":
			gotMaybe = true
			for _, p := range ep.Parameters {
				if p.In == "query" && p.Name == "q" {
					if p.Schema == nil || !p.Schema.Nullable {
						t.Fatalf("q schema=%+v", p.Schema)
					}
					if ep.RequestBody != nil {
						t.Fatal("query must not be body")
					}
				}
			}
		}
	}
	if !gotItems || !gotMaybe {
		t.Fatalf("endpoints=%+v", c.Endpoints)
	}
}

func TestSecondLevelInheritance(t *testing.T) {
	dir := t.TempDir()
	body := `
from pydantic import BaseModel
class BaseEntity(BaseModel):
    id: int
class User(BaseEntity):
    name: str
`
	_ = os.WriteFile(filepath.Join(dir, "models.py"), []byte(body), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	_ = c
	// ensure model index contains User with inherited field via route
	body2 := `
from fastapi import APIRouter
from models import User
router = APIRouter()
@router.get("/u", response_model=User)
def u():
    pass
`
	_ = os.WriteFile(filepath.Join(dir, "routes.py"), []byte(body2), 0644)
	c2, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	var epFound bool
	for _, ep := range c2.Endpoints {
		if ep.Responses["200"] != nil && ep.Responses["200"].Properties != nil {
			if ep.Responses["200"].Properties["id"] != nil && ep.Responses["200"].Properties["name"] != nil {
				epFound = true
			}
		}
	}
	if !epFound {
		t.Fatal("expected User with id and name from BaseEntity")
	}
}

func TestMultilineDecoratorReturnAnnotation(t *testing.T) {
	dir := t.TempDir()
	body := `
from fastapi import APIRouter, Query, Path
from pydantic import BaseModel
class UserOut(BaseModel):
    id: int
router = APIRouter()
@router.get(
    "/multi",
    tags=["x"],
)
async def get_multi(
    q: str = Query(None, alias="q"),
    user_id: int = Path(...),
) -> UserOut:
    pass
`
	_ = os.WriteFile(filepath.Join(dir, "m.py"), []byte(body), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("n=%d", len(c.Endpoints))
	}
	ep := c.Endpoints[0]
	if ep.Responses["200"] == nil || ep.Responses["200"].Properties["id"] == nil {
		t.Fatalf("response=%+v", ep.Responses["200"])
	}
	var hasPath, hasQuery bool
	for _, p := range ep.Parameters {
		if p.In == "path" && p.Name == "user_id" {
			hasPath = true
		}
		if p.In == "query" && p.Name == "q" {
			hasQuery = true
		}
		if p.In == "query" && p.Name == "user_id" {
			t.Fatal("path param in query")
		}
	}
	if !hasPath || !hasQuery {
		t.Fatalf("params=%+v", ep.Parameters)
	}
}

func TestCrossFileIncludeRouterParseChanged(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "app.py"), []byte(`
from fastapi import FastAPI
from users import router as users_router
app = FastAPI()
app.include_router(users_router, prefix="/api")
`), 0644)
	_ = os.WriteFile(filepath.Join(dir, "users.py"), []byte(`
from fastapi import APIRouter
from pydantic import BaseModel
class User(BaseModel):
    name: str
router = APIRouter(prefix="/users")
@router.get("/me", response_model=User)
def me():
    pass
`), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].Path != "/api/users/me" {
		t.Fatalf("eps=%+v", c.Endpoints)
	}
	c2, err := New().ParseChanged(dir, []string{filepath.Join(dir, "users.py")})
	if err != nil {
		t.Fatal(err)
	}
	if len(c2.Endpoints) == 0 {
		t.Fatal("expected dependent route from app include")
	}
}

func TestMalformedPythonRoutesNoPanic(t *testing.T) {
	dir := t.TempDir()
	body := `
from fastapi import APIRouter
router = APIRouter()
@router.get("/x", response_model=)
def broken
@router.get("/ok")
def fine():
    pass
`
	_ = os.WriteFile(filepath.Join(dir, "bad.py"), []byte(body), 0644)
	if _, err := New().Parse(dir); err != nil {
		t.Fatal(err)
	}
}

func TestFieldEllipsisRequired(t *testing.T) {
	dir := t.TempDir()
	body := `
from typing import Optional
from fastapi import APIRouter
from pydantic import BaseModel, Field

class ItemCreate(BaseModel):
    name: str
    price: float = Field(..., gt=0)
    sku: str = Field(default=..., min_length=1)
    note: str = Field(default="")
    opt: Optional[str] = Field(...)
    qty: int = Field(gt=0)
    empty: int = Field()
    note2: str | None = Field(description="optional value")
    plain: Optional[int]
    with_default: Optional[int] = None
    positional: int = Field(0, ge=0)
    factory: list[str] = Field(default_factory = list)
    nested: str = Field(description="default=0, xyz", examples=["a", "b"])
    multi: int = Field(
        gt=0,
        default=4,
    )

router = APIRouter()

@router.post("/items")
def create_item(req: ItemCreate):
    pass
`
	_ = os.WriteFile(filepath.Join(dir, "items.py"), []byte(body), 0o644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].RequestBody == nil {
		t.Fatalf("unexpected endpoints: %+v", c.Endpoints)
	}
	props := c.Endpoints[0].RequestBody.Properties
	if !props["name"].Required || !props["price"].Required || !props["sku"].Required {
		t.Fatalf("expected name, price, sku required, got name=%v price=%v sku=%v",
			props["name"].Required, props["price"].Required, props["sku"].Required)
	}
	for _, name := range []string{"qty", "empty", "nested", "opt", "note2", "plain"} {
		if props[name] == nil || !props[name].Required {
			t.Errorf("expected %s to be required", name)
		}
	}
	for _, name := range []string{"note", "with_default", "positional", "factory", "multi"} {
		if props[name] == nil || props[name].Required {
			t.Errorf("expected %s to be optional", name)
		}
	}
	for _, name := range []string{"opt", "note2", "plain", "with_default"} {
		if props[name] == nil || !props[name].Nullable {
			t.Errorf("expected %s to be nullable", name)
		}
	}
}

func TestModuleRouterPrefixes(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "routers"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"main.py": `from .routers import users as people, items
from fastapi import FastAPI
app = FastAPI()
app.include_router(people.router, prefix="/api")
app.include_router(items.router, tags=["catalog"], prefix = "/shop")
`,
		"other.py": `import routers.users
app.include_router(routers.users.router, prefix="/legacy")`,
		"routers/users.py": `router = APIRouter(prefix = "/v1/users")
@router.get("/{user_id}")
def get_user(user_id: int): pass`,
		"routers/items.py": `router = APIRouter(prefix="/items")
@router.get("/list")
def items(): pass`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		file string
		want []string
	}{
		{"", []string{"/api/v1/users/{user_id}", "/legacy/v1/users/{user_id}", "/shop/items/list"}},
		{"main.py", []string{"/api/v1/users/{user_id}", "/shop/items/list"}},
		{"routers/users.py", []string{"/api/v1/users/{user_id}", "/legacy/v1/users/{user_id}"}},
	} {
		c, err := New().Parse(dir)
		if tc.file != "" {
			c, err = New().ParseChanged(dir, []string{tc.file})
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Endpoints) != len(tc.want) {
			t.Fatalf("%s: got %+v, want %v", tc.file, c.Endpoints, tc.want)
		}
		for i, ep := range c.Endpoints {
			if ep.Path != tc.want[i] {
				t.Errorf("%s: got %s, want %s", tc.file, ep.Path, tc.want[i])
			}
		}
	}
}

func TestConvertedPathAndAnnotatedBody(t *testing.T) {
	dir := t.TempDir()
	for file, src := range map[string]string{
		"models.py": `from pydantic import BaseModel
class Item(BaseModel):
    name: str
class BatchRequest(BaseModel):
    name: str`,
		"main.py": `import typing
from typing import Annotated
from models import Item, BatchRequest
from fastapi import Body, FastAPI, APIRouter
app = FastAPI()
router = APIRouter()
app.include_router(router, prefix="/teams/{team:int}")
@router.get("/files/{file_path:path}")
def get_file(team: int, file_path: str): pass
@app.post("/items")
def create_item(item: Annotated[Item, Body()]): pass
@app.post("/batch")
def batch(items: typing.Annotated[list[BatchRequest], Body(description="a,b")], count: int = 1): pass
@app.get("/blob/{key:custom}")
def blob(): pass`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, changed := range []bool{false, true} {
		c, err := New().Parse(dir)
		want := 4
		if changed {
			c, err = New().ParseChanged(dir, []string{"models.py"})
			want = 2
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Endpoints) != want {
			t.Fatalf("changed=%v: %+v", changed, c.Endpoints)
		}
		for _, ep := range c.Endpoints {
			switch ep.Path {
			case "/teams/{team}/files/{file_path}":
				if len(ep.Parameters) != 2 || ep.Parameters[0].Schema.Type != "integer" || ep.Parameters[0].Name != "team" || ep.Parameters[1].Name != "file_path" {
					t.Fatalf("bad parameters %+v", ep.Parameters)
				}
				for _, p := range ep.Parameters {
					if p.In != "path" || !p.Required {
						t.Errorf("bad path parameter %+v", p)
					}
				}
			case "/blob/{key}":
				if len(ep.Parameters) != 1 || ep.Parameters[0].Name != "key" || ep.Parameters[0].In != "path" || !ep.Parameters[0].Required {
					t.Errorf("missing parameter %+v", ep)
				}
			case "/items":
				if ep.RequestBody == nil || ep.RequestBody.Properties["name"] == nil || len(ep.Parameters) != 0 {
					t.Errorf("missing body %+v", ep)
				}
			case "/batch":
				if ep.RequestBody == nil || ep.RequestBody.Items == nil || ep.RequestBody.Items.Properties["name"] == nil || len(ep.Parameters) != 1 || ep.Parameters[0].Name != "count" {
					t.Errorf("bad batch %+v", ep)
				}
			default:
				t.Errorf("unexpected path %s", ep.Path)
			}
		}
	}
}

func TestFastAPIBodyShapesAndQueryModels(t *testing.T) {
	dir := t.TempDir()
	models := `from pydantic import BaseModel, Field
class Item(BaseModel):
    name: str
    price: float
class Filter(BaseModel):
    q: str
    page: int = 1
    tag: str = Field(alias="label")`
	src := `from typing import Annotated
from fastapi import FastAPI, Body, Query, Depends
from models import Item, Filter
app = FastAPI()
@app.post("/plain")
def plain(item: Item = Body(embed=False)): pass
@app.post("/embed")
def embed(item: Annotated[Item, Body(embed=True)]): pass
@app.post("/legacy")
def legacy(item: Item = Body(..., embed = True)): pass
@app.post("/optional")
def optional(item: Annotated[Item | None, Body(alias="payload", embed=True)] = None): pass
@app.post("/multi")
def multi(item: Item, user: Item, count: int = Body(1), q: str = "a", db = Depends(get_db)): pass
@app.get("/query")
def query(f: Annotated[Filter, Query()]): pass
@app.get("/old")
def old(f: Filter = Query()): pass`
	for name, data := range map[string]string{"models.py": models, "app.py": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, incremental := range []bool{false, true} {
		c, err := New().Parse(dir)
		if incremental {
			c, err = New().ParseChanged(dir, []string{"models.py"})
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Endpoints) != 7 {
			t.Fatalf("incremental=%v: %+v", incremental, c.Endpoints)
		}
		for _, ep := range c.Endpoints {
			body := ep.RequestBody
			if ep.Method == "GET" {
				if body != nil || len(ep.Parameters) != 3 {
					t.Errorf("%s unexpected query binding %+v", ep.Path, ep)
					continue
				}
				want := map[string]bool{"q": true, "label": true, "page": false}
				for _, p := range ep.Parameters {
					required, ok := want[p.Name]
					if !ok || p.In != "query" || required != p.Required || (p.Name == "page" && p.Schema.Type != "integer") {
						t.Errorf("unexpected query parameter %+v", p)
					}
					delete(want, p.Name)
				}
				continue
			}
			if body == nil || ep.RequestBodyRequired == nil || *ep.RequestBodyRequired != (ep.Path != "/optional") {
				t.Errorf("%s incorrect body binding %+v", ep.Path, ep)
				continue
			}
			props := body.Properties
			switch ep.Path {
			case "/plain":
				if props["name"] == nil || props["price"] == nil {
					t.Errorf("unexpected wrapper: %v", props)
				}
			case "/legacy", "/embed":
				if len(props) != 1 || props["item"] == nil || !props["item"].Required || props["item"].Properties["price"] == nil {
					t.Errorf("bad embedded request %v", props)
				}
			case "/optional":
				if len(props) != 1 || props["payload"] == nil || props["payload"].Required {
					t.Errorf("bad optional body %v", props)
				}
			case "/multi":
				if len(props) != 3 || props["item"] == nil || props["user"] == nil || !props["item"].Required || !props["user"].Required || props["count"] == nil || props["count"].Required || props["count"].Type != "integer" || len(ep.Parameters) != 1 || ep.Parameters[0].Name != "q" {
					t.Errorf("bad multiple body fields %v", props)
				}
			}
		}
	}
}

func TestHTTPBindings(t *testing.T) {
	dir := t.TempDir()
	src := `from fastapi import FastAPI, Form, File, Header, UploadFile, Cookie
from typing import Annotated
app=FastAPI()
@app.post("/form")
def form(username: Annotated[str, Form()], age: int = Form(None)): pass
@app.post("/files")
def files(f: UploadFile = File(...), note: str = Form(...), blobs: Annotated[list[UploadFile], File(alias="images")] = None): pass
@app.post("/single")
def single(photo: UploadFile): pass
@app.post("/bytes")
def raw(data: bytes = File(None)): pass
@app.get("/header")
def hdr(x_token: Annotated[str, Header()], sid: Annotated[str | None, Cookie()], trace_id: str = Header(None, convert_underscores=False), q: str = Header(..., alias="X_Id"), token: str = Cookie(None, alias="alias")): pass`
	if err := os.WriteFile(filepath.Join(dir, "api.py"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil || len(c.Endpoints) != 5 {
		t.Fatalf("%v %+v", err, c)
	}
	for _, ep := range c.Endpoints {
		if ep.Path == "/header" {
			want := map[string]bool{"header.x-token": true, "cookie.sid": true, "header.trace_id": false, "header.X_Id": true, "cookie.alias": false}
			for _, p := range ep.Parameters {
				key := p.In + "." + p.Name
				v, ok := want[key]
				if !ok || v != p.Required {
					t.Errorf("unexpected %+v", p)
				}
				delete(want, key)
			}
			if len(want) > 0 || ep.RequestBody != nil {
				t.Errorf("missing %v", want)
			}
			continue
		}
		ct := "multipart/form-data"
		if ep.Path == "/form" {
			ct = "application/x-www-form-urlencoded"
		}
		if len(ep.Parameters) > 0 || ep.RequestContentType != ct || ep.RequestBody == nil || ep.RequestBodyRequired == nil || *ep.RequestBodyRequired != (ep.Path != "/bytes") {
			t.Errorf("bad binding %+v", ep)
			continue
		}
		f := ep.RequestBody.Properties
		switch ep.Path {
		case "/form":
			if len(f) != 2 || f["username"] == nil || !f["username"].Required || f["age"] == nil || f["age"].Required || f["age"].Type != "integer" {
				t.Errorf("form %v", f)
			}
		case "/files":
			if len(f) != 3 || f["note"] == nil || f["f"] == nil || f["f"].Format != "binary" || f["images"] == nil || f["images"].Items == nil || f["images"].Items.Format != "binary" || f["images"].Required {
				t.Errorf("files %v", f)
			}
		default:
			if len(f) != 1 {
				t.Errorf("missing wrapper %v", f)
			}
			for _, v := range f {
				if v.Type != "string" || v.Format != "binary" {
					t.Errorf("file type %+v", v)
				}
			}
		}
	}
}

func TestDependencyParametersAndResponseStatus(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"deps.py": `def token(x_dep: Annotated[str, Header()], again = Depends(common)): pass
async def common(dq: int = Query(...), auth: str = Depends(token)): pass`,
		"app.py": `from .deps import common as lookup
class Created(BaseModel):
    id: int
@app.post("/new", status_code=201, response_model = Created)
def create(info: Annotated[str, Depends(lookup)], also=Depends(lookup)): pass
@app.delete("/gone", dependencies=[Depends(lookup)], status_code=status.HTTP_204_NO_CONTENT)
def remove(): pass
@app.get("/other")
def other(): pass`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := New().ParseChanged(dir, []string{filepath.Join(dir, "deps.py")})
	if err != nil || len(c.Endpoints) != 2 {
		t.Fatalf("%v %+v", err, c)
	}
	for _, ep := range c.Endpoints {
		keys := map[string]bool{}
		for _, p := range ep.Parameters {
			keys[p.Key()] = p.Required
		}
		if len(ep.Parameters) != 2 || !keys["query.dq"] || !keys["header.x-dep"] {
			t.Errorf("params: %+v", ep.Parameters)
		}
		code := map[string]string{"/new": "201", "/gone": "204"}[ep.Path]
		if code == "201" {
			if model := ep.Responses[code]; model == nil || model.Properties["id"] == nil {
				t.Errorf("missing response model: %+v", model)
			}
		}
		if schema, ok := ep.Responses[code]; len(ep.Responses) != 1 || !ok || code == "204" && schema != nil {
			t.Errorf("responses: %+v", ep.Responses)
		}
	}
}
