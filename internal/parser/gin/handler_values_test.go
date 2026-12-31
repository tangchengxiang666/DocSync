package gin

import "testing"

func TestHandlerValuesRespectReceiverAndScope(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, `package main
import "github.com/gin-gonic/gin"
type Other struct{}
func (Other) Param(key string) int {return 1}
func (Other) Error() int {return 2}
func setup(r *gin.Engine){
	r.GET("/files/*filepath", func(ctx *gin.Context){
		c:=ctx
		err:=errors.New("oops")
		msg:=err.Error()
		cookie,_:=c.Cookie("sid")
		list,_:=c.GetQueryArray("list")
		obj:=gin.H{"error":msg,"q":c.Query("q"),"tags":ctx.QueryArray("tags")}
		if true {c:=Other{}; c.Param("fake")}
		other:=Other{}
		c.JSON(200,gin.H{
			"path": c.Param("filepath"),"obj":obj,"error":err.Error(),
			"cookie":cookie,"list":list,"constructed":errors.New("oops").Error(),
			"nested":gin.H{"header":ctx.GetHeader("X-Token")},
			"param":other.Param("bad"),"number":other.Error(),"detail":ctx.Error(err),
		})
	})
	r.GET("/err", onError)
}
func onError(c *gin.Context) {
	if err:=work();err!=nil{c.JSON(400,gin.H{"error":err.Error()})}
}`)
	contract, err := New().Parse(dir)
	if err != nil || len(contract.Endpoints) != 2 {
		t.Fatalf("parse: %+v, %v", contract, err)
	}
	for _, ep := range contract.Endpoints {
		if ep.Path == "/err" {
			if ep.Responses["400"].Properties["error"].Type != "string" {
				t.Error("lost err.Error()")
			}
			continue
		}
		for _, p := range ep.Parameters {
			if p.Name == "bad" || p.Name == "fake" {
				t.Errorf("foreign parameter: %+v", p)
			}
		}
		props := ep.Responses["200"].Properties
		for _, key := range []string{"error", "path", "cookie", "constructed"} {
			if props[key] == nil || props[key].Type != "string" {
				t.Errorf("missing string: %s", key)
			}
		}
		for _, key := range []string{"param", "number", "detail"} {
			if props[key] == nil || props[key].Type == "string" {
				t.Errorf("unexpected string: %s", key)
			}
		}
		obj := props["obj"].Properties
		if obj["q"].Type != "string" || obj["tags"].Items.Type != "string" || props["list"].Items.Type != "string" || obj["error"].Type != "string" || props["nested"].Properties["header"].Type != "string" {
			t.Error("lost nested values")
		}
	}
}
