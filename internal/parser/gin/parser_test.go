package gin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeApp(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "routes.go"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestGroupedRoutesAndBindJSON(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
type UserReq struct {
	Name string `+"`json:\"name\" binding:\"required\"`"+`
	Secret string `+"`json:\"-\"`"+`
}
type UserResp struct { ID int `+"`json:\"id\"`"+` }
func setup(r *gin.Engine) {
	v1 := r.Group("/api/v1")
	users := v1.Group("/users")
	users.GET("/:id", getUser)
}
func getUser(c *gin.Context) {
	var req UserReq
	_ = c.ShouldBindJSON(&req)
	c.JSON(200, UserResp{ID: 1})
}
`)
	p := New()
	c, err := p.Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, ep := range c.Endpoints {
		if ep.Method == "GET" && strings.Contains(ep.Path, "{id}") {
			found = true
			if ep.RequestBody == nil || ep.RequestBody.Properties["name"] == nil {
				t.Fatalf("body=%+v", ep.RequestBody)
			}
			if ep.RequestBody.Properties["secret"] != nil {
				t.Fatal("json:- should omit")
			}
		}
	}
	if !found {
		t.Fatal("route missing")
	}
}

func TestNoFalseRouteFromHeaderGet(t *testing.T) {
	dir := t.TempDir()
	body := `package main
import "github.com/gin-gonic/gin"
func setup(r *gin.Engine) {
  r.GET("/ok", func(c *gin.Context) {
    _ = c.Request.Header.Get("X-Token")
  })
}
`
	writeApp(t, dir, body)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].Path != "/ok" {
		t.Fatalf("eps=%+v", c.Endpoints)
	}
}

func TestParseChanged(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
func setup(r *gin.Engine) { r.GET("/ping", ping) }
func ping(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) }
`)
	path := filepath.Join(dir, "routes.go")
	changed, err := New().ParseChanged(dir, []string{path})
	if err != nil {
		t.Fatal(err)
	}
	if len(changed.Endpoints) == 0 {
		t.Fatal("expected endpoints")
	}
}

func TestGinHLiterals(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
func setup(r *gin.Engine) {
  r.GET("/h", func(c *gin.Context) {
    c.JSON(200, gin.H{"ok": true, "msg": "hi", "count": 42})
  })
}
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	sch := c.Endpoints[0].Responses["200"]
	if sch.Properties["ok"].Type != "boolean" || sch.Properties["msg"].Type != "string" || sch.Properties["count"].Type != "integer" {
		t.Fatalf("props=%+v", sch.Properties)
	}
}

func TestChainedGroup(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
func setup(r *gin.Engine) {
  r.Group("/api").Group("/v1").GET("/ping", ping)
}
func ping(c *gin.Context) {}
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].Path != "/api/v1/ping" {
		t.Fatalf("eps=%+v", c.Endpoints)
	}
}

func TestGenericResultReceiverBind(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
type Result[T any] struct { Data T `+"`json:\"data\"`"+` }
type UserResp struct { ID int `+"`json:\"id\"`"+` }
type UserReq struct { Name string `+"`json:\"name\" form:\"name\"`"+` }
type UserController struct{}
func getUser(c *gin.Context) {
  req := UserReq{}
  _ = c.ShouldBindQuery(&req)
  c.JSON(200, UserResp{ID: 1})
}
func setup(r *gin.Engine) {
  r.GET("/user", getUser)
}
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	ep := c.Endpoints[0]
	if ep.Responses["200"] == nil || ep.Responses["200"].Properties["id"] == nil {
		t.Fatalf("resp=%+v", ep.Responses["200"])
	}
	var hasName bool
	for _, p := range ep.Parameters {
		if p.Name == "name" {
			hasName = true
		}
	}
	if !hasName {
		t.Fatalf("params=%+v", ep.Parameters)
	}
}

func TestParseChangedModelSliceAndFuncLit(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
func setup(r *gin.Engine) {
  r.GET("/u", userHandler)
}
func userHandler(c *gin.Context) {
  u := []User{{Name: "a"}}
  c.JSON(200, u)
}
`)
	model := filepath.Join(dir, "model.go")
	_ = os.WriteFile(model, []byte(`package main
type User struct { Name string `+"`json:\"name\"`"+` }
`), 0644)
	out, err := New().ParseChanged(dir, []string{model})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Endpoints) == 0 {
		t.Fatal("expected route affected by User dto change")
	}
}

func TestGinHWithVarsAndStructs(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
type UserResp struct { ID int `+"`json:\"id\"`"+` }
func h(c *gin.Context) {
  userVar := UserResp{ID: 2}
  c.JSON(200, gin.H{"code": 0, "user": UserResp{}, "u": userVar})
}
func setup(r *gin.Engine) { r.GET("/h", h) }
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	sch := c.Endpoints[0].Responses["200"]
	if sch.Properties["code"].Type != "integer" {
		t.Fatalf("code=%+v", sch.Properties["code"])
	}
	if sch.Properties["user"] == nil || sch.Properties["user"].Properties["id"] == nil {
		t.Fatalf("user=%+v", sch.Properties["user"])
	}
	if sch.Properties["u"] == nil || sch.Properties["u"].Properties["id"] == nil {
		t.Fatalf("u=%+v", sch.Properties["u"])
	}
}

func TestJSONVarDeclResponse(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
type UserResp struct {
  ID int `+"`json:\"id\"`"+`
  Name string `+"`json:\"name\"`"+`
}
func h(c *gin.Context) {
  var resp UserResp
  c.JSON(200, resp)
}
func setup(r *gin.Engine) { r.GET("/r", h) }
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	sch := c.Endpoints[0].Responses["200"]
	if sch.Properties["id"] == nil || sch.Properties["name"] == nil {
		t.Fatalf("resp=%+v", sch)
	}
}

func TestJSONArrayVarResponse(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
type UserResp struct { ID int `+"`json:\"id\"`"+` }
func h(c *gin.Context) {
  u := []UserResp{}
  c.JSON(200, u)
}
func setup(r *gin.Engine) { r.GET("/arr", h) }
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	sch := c.Endpoints[0].Responses["200"]
	if sch.Type != "array" || sch.Items == nil || sch.Items.Properties["id"] == nil {
		t.Fatalf("sch=%+v", sch)
	}
}

func TestGinPathParamsGeneratedFromTemplateWithoutCParam(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
func handlerWithoutParam(c *gin.Context) {
  c.JSON(200, gin.H{"ok": true})
}
func setup(r *gin.Engine) {
  r.GET("/v:ver/a/:id/items/file-:itemId", handlerWithoutParam)
}
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("expected 1 endpoint, got %+v", c.Endpoints)
	}
	got := map[string]bool{}
	for _, p := range c.Endpoints[0].Parameters {
		if p.In == "path" && p.Required {
			got[p.Name] = true
		}
	}
	if c.Endpoints[0].Path != "/v{ver}/a/{id}/items/file-{itemId}" || !got["id"] || !got["itemId"] || !got["ver"] || len(c.Endpoints[0].Parameters) != 3 {
		t.Fatalf("expected all three path params, got %+v", c.Endpoints[0])
	}
}

func TestAnyMatchMethodsAndGroups(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import ("github.com/gin-gonic/gin"; h "net/http")
func ping(c *gin.Context) {}
func register(r *gin.Engine) {
    r.Any("/ping",ping)
    api:=r.Group("/api")
    api.Any("/files/:id",ping)
    api.Match([]string{"GET",h.MethodPost,"GET"}, "/multi/:id", func(c *gin.Context){ c.Query("q") })
    r.Match([]string{"PUT","PATCH"}, "/update", ping)
    r.Handle(h.MethodDelete,"/gone",ping)
    r.GET("/ok",ping)
}`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"GET /api/multi/{id}": true, "POST /api/multi/{id}": true, "PUT /update": true, "PATCH /update": true, "DELETE /gone": true, "GET /ok": true}
	for _, method := range strings.Fields("GET POST PUT PATCH DELETE HEAD OPTIONS TRACE") {
		want[method+" /ping"] = true
		want[method+" /api/files/{id}"] = true
	}
	for _, ep := range c.Endpoints {
		key := ep.Method + " " + ep.Path
		if !want[key] {
			t.Errorf("unexpected %s", key)
		}
		if ep.Path == "/api/multi/{id}" && len(ep.Parameters) != 2 {
			t.Errorf("lost handler or path %v", ep.Parameters)
		}
		delete(want, key)
	}
	if len(want) > 0 {
		t.Errorf("missing routes %v", want)
	}
}
