package express

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestRouteArraysAndMountedChains(t *testing.T) {
	dir := t.TempDir()
	for file, src := range map[string]string{
		"app.js": `const users=require('./users');
app.use(['/api', '/v1'],auth, users);
app.get(['/a', ['/ghost', '/b'].map(transform), ['/b'], '/a', variable, '/dynamic/' + key, /^\/regex$/], list);
app.get(['setting']);
// app.get(['/fake','/ignored'], list);
`,
		"users.js": `router.route(['/users','/users/:id']).get(list).patch((req,res)=>{
  const {active=true}=req.body;
  res.json({ok:true});
});
router.get([ /* ignored */ '/one,two', '/three/:key', ], (req,res)=>res.json({q:req.query.q}));`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, changed := range []string{"", "app.js", "users.js"} {
		var c *ir.Contract
		var err error
		if changed == "" {
			c, err = New().Parse(dir)
		} else {
			c, err = New().ParseChanged(dir, []string{changed})
		}
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{}
		if changed != "users.js" {
			want["GET /a"] = 0
			want["GET /b"] = 0
		}
		for _, prefix := range []string{"/api", "/v1"} {
			for _, method := range []string{"GET", "PATCH"} {
				want[method+" "+prefix+"/users"] = 0
				want[method+" "+prefix+"/users/{id}"] = 1
			}
			want["GET "+prefix+"/one,two"] = 1
			want["GET "+prefix+"/three/{key}"] = 2
		}
		for _, ep := range c.Endpoints {
			k := ep.Method + " " + ep.Path
			if n, ok := want[k]; !ok || len(ep.Parameters) != n {
				t.Errorf("changed %q unexpected %s or parameters %+v", changed, k, ep.Parameters)
			}
			if ep.Method == "PATCH" && (ep.RequestBody == nil || ep.RequestBody.Properties["active"] == nil || ep.RequestBody.Properties["active"].Type != "boolean") {
				t.Errorf("handler lost for %s", k)
			}
			delete(want, k)
		}
		if len(want) != 0 {
			t.Errorf("changed %q missing %v", changed, want)
		}
	}
}

func TestNestedBodyPatterns(t *testing.T) {
	dir := t.TempDir()
	src := `app.post(['/p1','/p2'],(req,res)=>{
  const {profile={}, person: alias={}, settings={ child:{} }, list=[]}=req.body;
  const {profile:{city:home, flags:{active=true}={}}={}}=req.body;
  const {profile:{country}}=req.body;
  const {ignored:{bad}}=other;
  res.json({});
});`
	if err := os.WriteFile(filepath.Join(dir, "body.js"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil || len(c.Endpoints) != 2 {
		t.Fatalf("routes: %+v, %v", c, err)
	}
	for _, ep := range c.Endpoints {
		if ep.RequestBody == nil {
			t.Fatalf("%s missing body", ep.Path)
		}
		p := ep.RequestBody.Properties
		if len(p) != 4 || p["person"] == nil || p["person"].Type != "object" || p["settings"].Properties["child"].Type != "object" || p["list"].Type != "array" {
			t.Fatalf("body fields: %+v", p)
		}
		fields := p["profile"].Properties
		if len(fields) != 3 || fields["city"] == nil || fields["country"] == nil || fields["flags"].Properties["active"].Type != "boolean" {
			t.Fatalf("nested bindings: %+v", fields)
		}
	}
}
