package runner_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/runner"
)

func scanFixture(t *testing.T, lang string, files map[string]string) *ir.Contract {
	t.Helper()
	dir := t.TempDir()
	for file, text := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c, _, err := runner.ParseCode(runner.ScanOptions{Src: dir, Lang: lang})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) == 0 {
		t.Fatal("no endpoints")
	}
	return c
}

func operation(t *testing.T, c *ir.Contract, method, path string) ir.Endpoint {
	t.Helper()
	for _, ep := range c.Endpoints {
		if ep.Method == method && ep.Path == path {
			return ep
		}
	}
	t.Fatalf("missing %s %s", method, path)
	return ir.Endpoint{}
}

func assertParams(t *testing.T, ep ir.Endpoint, want ...string) {
	t.Helper()
	got := map[string]bool{}
	for _, v := range ep.Parameters {
		got[v.Key()] = true
	}
	for _, k := range want {
		if !got[k] {
			t.Errorf("%s missing %s in %v", ep.Path, k, got)
		}
	}
	if len(ep.Parameters) != len(want) {
		t.Errorf("%s parameters %v, want %v", ep.Path, got, want)
	}
}

func assertStatus(t *testing.T, ep ir.Endpoint, code string) {
	t.Helper()
	if _, ok := ep.Responses[code]; !ok || len(ep.Responses) != 1 {
		t.Errorf("%s responses %v, want %s", ep.Path, ep.Responses, code)
	}
}

func TestDjangoRouteGroupsAndSerializerFields(t *testing.T) {
	c := scanFixture(t, "django", map[string]string{"urls.py": `class Data(serializers.Serializer):
    names = serializers.ListSerializer(child=serializers.CharField())
    meta = serializers.DictField(child=serializers.IntegerField())
    objs = serializers.ListField(child=serializers.DictField())
    multi = serializers.MultipleChoiceField(choices=["a","b"])
class Create(generics.CreateAPIView):
    serializer_class=Data
@api_view(["GET"])
def opt(request,*args,**kwargs): pass
urlpatterns=[
    path("add/",Create.as_view()),
    re_path(r"^cap/(v1/)?y/$",opt),
    re_path(r"^alt/(?:v1|v2)/z/$",opt),
    re_path(r"^star/(?:v1/)*w/$",opt),
    re_path(r"^plus/(?:v1/)+p/$",opt),
    re_path(r"^nc/(?P<id>\d+)?/q/$",opt),
    re_path(r"^combined/(?:foo|bar)/(?P<key>\d+)/$",opt)]
`})
	ep := operation(t, c, "POST", "/add")
	if ep.RequestBody == nil {
		t.Fatal("no body")
	}
	props := ep.RequestBody.Properties
	for name, kind := range map[string]string{"names": "string", "objs": "object", "multi": "string"} {
		f := props[name]
		if f == nil || f.Type != "array" || f.Items == nil || f.Items.Type != kind {
			t.Errorf("%s: %+v", name, f)
		}
	}
	if f := props["meta"]; f == nil || f.Type != "object" {
		t.Errorf("meta: %+v", f)
	}
	paths := []string{"/cap/y", "/cap/v1/y", "/alt/v1/z", "/alt/v2/z", "/star/w", "/star/v1/w", "/plus/v1/p", "/nc/{id}/q", "/nc//q", "/combined/foo/{key}", "/combined/bar/{key}"}
	for _, path := range paths {
		operation(t, c, "GET", path)
	}
	if len(c.Endpoints) != len(paths)+1 {
		t.Fatal(c.Endpoints)
	}
	b, _, err := patch.Export(c, patch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi.LoadBytes(b, true)
	if err != nil {
		t.Fatal(err)
	}
	if report := diff.Compare(c, doc); report.DriftedEndpoints != 0 {
		t.Errorf("Django round trip: %+v", report)
	}
}

func TestFastAPIClassAndSecurity(t *testing.T) {
	c := scanFixture(t, "fastapi", map[string]string{
		"deps.py": `class Common:
    def __init__(self, cq: str = Query(...), x_cls: str = Header(...)): pass
key=APIKeyHeader(name="X-Key")
`,
		"main.py": `from .deps import Common as Params, key
@app.get("/cls")
def cls(c=Depends(Params)):pass
@app.get("/auth")
def auth(k: Annotated[str, Security(key)]):pass
@app.get("/also")
def also(k: str = Security(key)):pass
`})
	assertParams(t, operation(t, c, "GET", "/cls"), "query.cq", "header.x-cls")
	data, _, err := patch.Export(c, patch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Components struct {
			SecuritySchemes map[string]struct{ Type, In, Name string }
		}
		Paths map[string]map[string]struct{ Security []map[string][]string }
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	for _, isJSON := range []bool{true, false} {
		orig := []byte(`{"openapi":"3.0.3","paths":{}}`)
		merged, err := patch.MergeSpecBytes(orig, isJSON, data)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(merged), "securitySchemes") || !strings.Contains(string(merged), "X-Key") {
			t.Errorf("lost scheme: %s", merged)
		}
		conflict := []byte(`{"openapi":"3.0.3","paths":{},"components":{"securitySchemes":{"APIKeyHeader":{"type":"http","scheme":"bearer"}}}}`)
		if _, err := patch.MergeSpecBytes(conflict, isJSON, data); err == nil {
			t.Fatal("overwrote shared security scheme")
		}
	}
	key := spec.Components.SecuritySchemes["APIKeyHeader"]
	if key.Type != "apiKey" || key.In != "header" || key.Name != "X-Key" {
		t.Errorf("security scheme: %+v", key)
	}
	for _, path := range []string{"/auth", "/also"} {
		assertParams(t, operation(t, c, "GET", path))
		s := spec.Paths[path]["get"].Security
		if len(s) != 1 || s[0]["APIKeyHeader"] == nil {
			t.Errorf("%s: %v", path, s)
		}
	}
}

func TestSpringFormMatrixAndStatus(t *testing.T) {
	c := scanFixture(t, "spring-boot", map[string]string{"Test.java": `@RestController
class Test {
 @PutMapping("/put")
 public void put(CreateReq req){}
 @PatchMapping("/patch")
 public void patch(CreateReq req){}
 @PostMapping("/upload")
 public void upload(MultipartFile file,@RequestParam("title") String title){}
 @GetMapping("/cars/{id}")
 public String list(@PathVariable int id,@MatrixVariable(value="color", pathVar="id") String color){return "";}
 @PostMapping("/add")
 @ResponseStatus(HttpStatus.CREATED)
 public String add(){return "";}
 @DeleteMapping("/del")
 @ResponseStatus(code=HttpStatus.NO_CONTENT)
 public void del(){}
}
class CreateReq {
 private String name;
 private int age;
}
`})
	for m, path := range map[string]string{"PUT": "/put", "PATCH": "/patch", "POST": "/upload"} {
		ep := operation(t, c, m, path)
		if ep.RequestBody == nil {
			t.Errorf("%s has no body", m)
			continue
		}
		if m == "POST" {
			if len(ep.Parameters) != 0 || ep.RequestBody.Properties["title"] == nil || ep.RequestContentType != "multipart/form-data" {
				t.Error(ep)
			}
		} else if ep.RequestBody.Properties["age"] == nil || ep.RequestContentType != "application/x-www-form-urlencoded" {
			t.Error(ep)
		}
	}
	assertStatus(t, operation(t, c, "POST", "/add"), "201")
	assertStatus(t, operation(t, c, "DELETE", "/del"), "204")
	assertParams(t, operation(t, c, "GET", "/cars/{id}{color}"), "path.id", "path.color")
	spec := []byte(`{"openapi":"3.0.3","paths":{"/upload":{"post":{"parameters":[{"in":"query","name":"title","required":true,"schema":{"type":"string"}}],"requestBody":{"content":{"multipart/form-data":{"schema":{"type":"object","required":["file"],"properties":{"file":{"type":"string","format":"binary"}}}}}}}}}}`)
	doc, err := openapi.LoadBytes(spec, true)
	if err != nil {
		t.Fatal(err)
	}
	upload := &ir.Contract{Endpoints: []ir.Endpoint{operation(t, c, "POST", "/upload")}}
	if report := diff.Compare(upload, doc); report.DriftedEndpoints != 0 {
		t.Errorf("query variant: %+v", report)
	}
}

func TestASPNETImplicitQueryAndStatus(t *testing.T) {
	c := scanFixture(t, "aspnet", map[string]string{"Foo.cs": `[ApiController]
[Route("api/[controller]")]
public class FooController:ControllerBase {
 [HttpGet("a")]
 public string A(string plain,int page)=>plain;
 [HttpGet("c/{id:int}")]
 public string C(int id,string plain)=>plain;
 [HttpPost("d")]
 public IActionResult D(string plain) {
   return StatusCode(201, plain);
 }
 [HttpGet("e")]
 public IActionResult E() => Ok();
}
`})
	assertParams(t, operation(t, c, "GET", "/api/Foo/a"), "query.plain", "query.page")
	assertParams(t, operation(t, c, "GET", "/api/Foo/c/{id}"), "path.id", "query.plain")
	ep := operation(t, c, "POST", "/api/Foo/d")
	assertParams(t, ep, "query.plain")
	assertStatus(t, ep, "201")
	if _, ok := operation(t, c, "GET", "/api/Foo/e").Responses["201"]; ok {
		t.Error("status leaked")
	}
}

func TestExpressRequestAccessors(t *testing.T) {
	c := scanFixture(t, "express", map[string]string{"index.js": `const api=express.Router()
api.get('/users/:id',(req,res)=>{req.get('X-Token');req.get('Accept');res.json({})})
api.post('/other',(incoming,out)=>{incoming.get('X-Custom');out.json({})})
app.get('env')
`})
	if len(c.Endpoints) != 2 {
		t.Errorf("false routes: %+v", c.Endpoints)
	}
	assertParams(t, operation(t, c, "GET", "/users/{id}"), "path.id", "header.x-token")
	operation(t, c, "POST", "/other")
}

func TestExpressHeaderReadBoundaries(t *testing.T) {
	c := scanFixture(t, "express", map[string]string{"index.js": `
app.route('/items').get((req,res)=>{
  // req.get('X-Comment')
  /* req.headers['x-example'] */
  const help = "req.header('X-Text')";
  req.get('X-' + suffix);
  req.headers[key];
  req.headers.authorization;
  req.header('Content-Type');
  req.get('X-Token');
  req.headers['x-token'];
  req.header("X-TOKEN");
  res.json([req.query["x-token"], req.headers.host]);
}).post((req,res)=>res.json(req.body.item))
`})
	if len(c.Endpoints) != 2 {
		t.Fatalf("unexpected routes: %+v", c.Endpoints)
	}
	get := operation(t, c, "GET", "/items")
	assertParams(t, get, "header.x-token", "header.host", "query.x-token")
	for _, p := range get.Parameters {
		if p.Required || p.Schema == nil || p.Schema.Type != "string" {
			t.Errorf("expected optional string: %+v", p)
		}
	}
	assertParams(t, operation(t, c, "POST", "/items"))
}

func TestFlaskRequestReadBoundaries(t *testing.T) {
	c := scanFixture(t, "flask", map[string]string{"app.py": `
class Upload(MethodView):
    def get(self): return request.cookies.get('sid')
    def post(self):
        """Example: request.headers.get('X-Example')"""
        # request.files.get('fake')
        request.form.get("dynamic" + suffix)
        request.headers.get('X-Token')
        request.headers["x-token"]
        request.headers.get('accept')
        request.headers.get('AUTHORIZATION')
        request.headers['Content-Type']
        request.files.getlist('attachments')
        request.files.get('attachments')
        request.form.get('title')
        request.form['title']
        return request.args.get("title")
app.add_url_rule("/upload", view_func=Upload.as_view("upload"))
def save():
    request.form.getlist("tags")
    return request.form.get("tags")
app.add_url_rule("/save", view_func=save, methods=["GET", "PATCH"])
`})
	assertParams(t, operation(t, c, "GET", "/upload"), "cookie.sid")
	up := operation(t, c, "POST", "/upload")
	assertParams(t, up, "query.title", "header.x-token")
	if up.RequestContentType != "multipart/form-data" || up.RequestBody == nil || len(up.RequestBody.Properties) != 2 {
		t.Fatalf("unexpected multipart body: %+v", up.RequestBody)
	}
	files := up.RequestBody.Properties["attachments"]
	if files == nil || files.Type != "array" || files.Items == nil || files.Items.Format != "binary" {
		t.Errorf("expected binary array: %+v", files)
	}
	if title := up.RequestBody.Properties["title"]; title == nil || !title.Required || up.RequestBodyRequired == nil || !*up.RequestBodyRequired {
		t.Error("indexed form field should make the body required")
	}
	if operation(t, c, "GET", "/save").RequestBody != nil {
		t.Error("form body leaked to GET")
	}
	save := operation(t, c, "PATCH", "/save")
	if save.RequestBody == nil || save.RequestBody.Properties["tags"] == nil || save.RequestBody.Properties["tags"].Type != "array" {
		t.Error("lost multi-valued field in add_url_rule view")
	}
}

func TestNestHttpCode(t *testing.T) {
	c := scanFixture(t, "nestjs", map[string]string{"a.ts": `@Controller('cats')
class Cats {
 @Post('a')
 @HttpCode(201)
 add(): string { return 'ok'; }
 @HttpCode(HttpStatus.NO_CONTENT)
 @Delete('d')
 del(): void {}
 @Get('b')
 get(): string {return 'ok';}
}`})
	assertStatus(t, operation(t, c, "POST", "/cats/a"), "201")
	assertStatus(t, operation(t, c, "DELETE", "/cats/d"), "204")
	assertStatus(t, operation(t, c, "GET", "/cats/b"), "200")
}

func TestGinRedirectDoesNotInventOrHideJSON(t *testing.T) {
	c := scanFixture(t, "gin", map[string]string{"routes.go": `package example
import "github.com/gin-gonic/gin"
import "net/http"
func routes(r *gin.Engine) {
    r.GET("/moved", func(c *gin.Context) {
        c.Redirect(http.StatusMovedPermanently, "/search")
    })
    r.GET("/mixed", func(c *gin.Context) {
        if c.Query("next") != "" {
            c.Redirect(http.StatusSeeOther, "/other")
            return
        }
        c.JSON(200, gin.H{"ok":true})
    })
}`})
	raw, _, err := patch.Export(c, patch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Responses map[string]struct {
				Description string
				Content     json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	redirect := doc.Paths["/moved"]["get"].Responses
	if len(redirect) != 1 || redirect["301"].Description != "Moved Permanently" || redirect["301"].Content != nil {
		t.Fatalf("wrong redirect contract: %s", raw)
	}
	mixed := doc.Paths["/mixed"]["get"].Responses
	if len(mixed) != 2 || mixed["303"].Description != "See Other" || mixed["303"].Content != nil || mixed["200"].Content == nil {
		t.Fatalf("wrong mixed response: %s", raw)
	}
}

func TestGinInputs(t *testing.T) {
	c := scanFixture(t, "gin", map[string]string{"main.go": `package main
import (
 "github.com/gin-gonic/gin"
 "github.com/gin-gonic/gin/binding"
)
type Input struct {
 Name string ` + "`" + `json:"name" form:"name"` + "`" + `
}
func upload(c *gin.Context){
 f,_:=c.FormFile("file")
 m,_:=c.MultipartForm()
 c.String(200,"%s:%s",f.Filename,m.Value["note"][0])
}
func post(c *gin.Context){
 c.String(200,"%s:%s",c.PostForm("title"),c.DefaultPostForm("type","t"))
}
func cookie(c *gin.Context){sid,_:=c.Cookie("sid");c.String(200,"%s",sid)}
func query(c *gin.Context){c.String(200,"%v:%s",c.QueryArray("tag"),c.QueryMap("filter")["id"])}
func bind(c *gin.Context){var data Input;c.Bind(&data);c.String(200,"%s",data.Name)}
func with(c *gin.Context){var data Input;c.ShouldBindWith(&data,binding.JSON);c.String(200,"%s",data.Name)}
func routes()*gin.Engine{
 r:=gin.New()
 r.POST("/upload",upload)
 r.POST("/post",post)
 r.GET("/cookie",cookie)
 r.GET("/query",query)
 r.POST("/bind",bind)
 r.POST("/with",with)
 return r
}
`})
	for path, fields := range map[string][]string{"/upload": {"file", "note"}, "/post": {"title", "type"}, "/bind": {"name"}, "/with": {"name"}} {
		ep := operation(t, c, "POST", path)
		if ep.RequestBody == nil {
			t.Errorf("%s missing body", path)
			continue
		}
		for _, name := range fields {
			if ep.RequestBody.Properties[name] == nil {
				t.Errorf("%s missing %s", path, name)
			}
		}
	}
	assertParams(t, operation(t, c, "GET", "/cookie"), "cookie.sid")
	ep := operation(t, c, "GET", "/query")
	assertParams(t, ep, "query.tag", "query.filter")
	for _, v := range ep.Parameters {
		if v.Schema.Type != map[string]string{"tag": "array", "filter": "object"}[v.Name] {
			t.Error(v)
		}
	}
}

func TestGinBinderSelection(t *testing.T) {
	c := scanFixture(t, "gin", map[string]string{"routes.go": `package main
type Search struct {
 Name string ` + "`" + `form:"q" json:"name"` + "`" + `
}
func query(c *gin.Context){ var s Search; c.Bind(&s); c.Query("q") }
func form(c *gin.Context){ var s Search; c.ShouldBindWith(&s,binding.FormPost) }
func save(c *gin.Context){ var s Search; c.ShouldBindWith(&s,binding.JSON) }
func routes(){
 r:=gin.Default()
 r.GET("/query",query)
 r.POST("/form",form)
 r.POST("/save",save)
}
`})
	assertParams(t, operation(t, c, "GET", "/query"), "query.q")
	for path, key := range map[string]string{"/form": "q", "/save": "name"} {
		ep := operation(t, c, "POST", path)
		if ep.RequestBody == nil || ep.RequestBody.Properties[key] == nil {
			t.Errorf("%s missing %s", path, key)
		}
	}
}
