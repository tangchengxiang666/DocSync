package express

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestBodyDestructuringLiteralDefaults(t *testing.T) {
	dir := t.TempDir()
	src := `const app = require("express")();
	app.post('/articles', (req,res)=>{
	  const {tags=[], count=1, ok=true, title="a,b", score:rank=1.25, words=["a","b"],
	         opts={id:42, flag:false}, unknown=factory(1,2)}=req.body;
	  const {page=1}=req.query;
	  const {unrelated=false}=other;
	  const message="const {fake=1}=req.body";
	  res.json({tags:req.body.tags})
	})`
	if err := os.WriteFile(filepath.Join(dir, "api.js"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil || len(c.Endpoints) != 1 {
		t.Fatalf("%+v: %v", c, err)
	}
	op := c.Endpoints[0]
	props := op.RequestBody.Properties
	want := map[string]string{"tags": "array", "count": "integer", "ok": "boolean", "title": "string", "score": "number", "words": "array", "opts": "object", "unknown": "string"}
	if len(props) != len(want) {
		t.Fatalf("body properties: %+v", props)
	}
	for name, typ := range want {
		if props[name] == nil || props[name].Type != typ || props[name].Required {
			t.Errorf("body.%s = %+v", name, props[name])
		}
	}
	if props["words"].Items.Type != "string" || props["opts"].Properties["id"].Type != "integer" ||
		len(op.Parameters) != 1 || op.Parameters[0].Name != "page" || op.Parameters[0].Schema.Type != "string" {
		t.Fatalf("literal types or query defaults: %+v", op)
	}
}

func TestExpressParser(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "app.ts"), []byte(`
import express from 'express';
import userRouter from './users';

const app = express();
app.use('/api/v1/users', userRouter);
`), 0o644)

	_ = os.WriteFile(filepath.Join(dir, "users.ts"), []byte(`
import { Router } from 'express';
const router = Router();

// 获取用户详情
router.get('/:id', (req, res) => {
  const { includeRoles } = req.query;
  res.json({ id: req.params.id });
});

// 创建用户
router.post('/', (req, res) => {
  const { username, email } = req.body;
  res.json({ username, email });
});

export default router;
`), 0o644)

	c, err := New().Parse(dir)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(c.Endpoints) != 2 {
		t.Fatalf("expected 2 endpoints, got %d (%+v)", len(c.Endpoints), c.Endpoints)
	}
	for _, ep := range c.Endpoints {
		switch ep.Method + " " + ep.Path {
		case "GET /api/v1/users/{id}":
			if ep.Summary != "获取用户详情" {
				t.Errorf("expected summary, got %q", ep.Summary)
			}
			if len(ep.Parameters) != 2 {
				t.Errorf("expected path id + query includeRoles, got %+v", ep.Parameters)
			}
		case "POST /api/v1/users":
			if ep.RequestBody == nil || ep.RequestBody.Properties["username"] == nil || ep.RequestBody.Properties["email"] == nil {
				t.Errorf("expected username/email body props, got %+v", ep.RequestBody)
			}
		default:
			t.Fatalf("unexpected endpoint %s %s", ep.Method, ep.Path)
		}
	}
}

func TestNestedMountsWithParamsAndChangedParent(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"z.js": `const api = require('./c');
app.use('/v1', api);
app.use('/v2', api);
app.get('/health', health);`,
		"c.js": `const groups = require('./b');
router.use('/tenants/:tenant', groups);`,
		"b.js": `const users = require('./a');
router.use('/teams/:team', users);`,
		"a.js": `router.use('/users', local);
local.use('/:user', detail);
detail.get('/profile', show);
detail.route('/photos/:id').delete(remove);`,
		"other.js": `app.get('/other', other);`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, changed := range []string{"", "z.js", "a.js"} {
		var c *ir.Contract
		var err error
		if changed == "" {
			c, err = New().Parse(dir)
		} else {
			c, err = New().ParseChanged(dir, []string{filepath.Join(dir, changed)})
		}
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{}
		for _, version := range []string{"v1", "v2"} {
			base := "/" + version + "/tenants/{tenant}/teams/{team}/users/{user}"
			want["GET "+base+"/profile"] = 3
			want["DELETE "+base+"/photos/{id}"] = 4
		}
		if changed != "a.js" {
			want["GET /health"] = 0
		}
		if changed == "" {
			want["GET /other"] = 0
		}
		for _, ep := range c.Endpoints {
			key := ep.Method + " " + ep.Path
			if count, ok := want[key]; !ok || len(ep.Parameters) != count {
				t.Errorf("changed=%q unexpected route or parameters: %s %+v", changed, key, ep.Parameters)
			}
			for _, p := range ep.Parameters {
				if p.In != "path" || !p.Required || p.Schema.Type != "string" {
					t.Errorf("incorrect path parameter: %+v", p)
				}
			}
			delete(want, key)
		}
		if len(want) != 0 {
			t.Errorf("changed=%q missing routes %v", changed, want)
		}
	}
}

func TestResponseStatusBelongsToItsOwnPayload(t *testing.T) {
	dir := t.TempDir()
	src := `app.post('/create', (req,res) => {
  if (!req.body['title']) return res.status(400).json({error:true});
  // res.status(404).json({removed:true});
  res.status(201);
  return res.json({id:1});
});`
	if err := os.WriteFile(filepath.Join(dir, "api.js"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil || len(c.Endpoints) != 1 {
		t.Fatalf("routes: %+v, error: %v", c, err)
	}
	responses := c.Endpoints[0].Responses
	if len(responses) != 2 {
		t.Fatalf("unexpected statuses: %v", responses)
	}
	for code, key := range map[string]string{"400": "error", "201": "id"} {
		if s := responses[code]; s == nil || len(s.Properties) != 1 || s.Properties[key] == nil {
			t.Errorf("wrong schema for %s: %+v", code, s)
		}
	}
}

func TestExpressHandlerBoundaries(t *testing.T) {
	dir := t.TempDir()
	src := `app.get('/first', getFirst);
app.post('/second', (req, res) => { res.json({ name: req.body.name }); }); app.get('/third', getThird);`
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 3 || c.Endpoints[0].RequestBody != nil || c.Endpoints[1].RequestBody == nil || c.Endpoints[2].RequestBody != nil {
		t.Fatalf("handler bodies leaked across route calls or a route was skipped: %+v", c.Endpoints)
	}
}

func TestExpressResponseFieldsAndOpaqueFallback(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "tasks.ts"), []byte(`
import { Router } from 'express';
const router = Router();

router.get('/tasks/:id', (req, res) => {
  res.json({ id: req.params.id, title: 'demo' });
});

router.get('/tasks-dynamic', (req, res) => {
  res.json(buildPayload());
});

export default router;
`), 0o644)

	code, err := New().Parse(dir)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	doc := &ir.Contract{
		Endpoints: []ir.Endpoint{
			{
				Method: "GET",
				Path:   "/tasks/{id}",
				Parameters: []ir.Parameter{
					{Name: "id", In: "path", Required: true, Schema: &ir.Schema{Type: "string"}},
				},
				Responses: map[string]*ir.Schema{
					"200": {
						Type: "object",
						Properties: map[string]*ir.Schema{
							"id":    {Type: "string"},
							"title": {Type: "string"},
						},
					},
				},
			},
			{
				Method:    "GET",
				Path:      "/tasks-dynamic",
				Responses: map[string]*ir.Schema{}, // bodyless 200
			},
		},
	}
	rep := diff.Compare(code, doc)
	if rep.DriftedEndpoints != 0 {
		t.Fatalf("expected 0 drifts for Express response extraction and opaque fallback, got %+v", rep.Endpoints)
	}
}

func TestExpressSameFileRouterMountPrefix(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "server.js"), []byte(`
const express = require('express');
const app = express();
const router = express.Router();

router.get('/:sku', (req, res) => {
  res.json({ sku: req.params.sku });
});

router.post('/', (req, res) => {
  const { sku } = req.body;
  res.json({ sku });
});

app.use('/api/stock', router);
`), 0o644)

	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"GET /api/stock/{sku}": true,
		"POST /api/stock":      true,
	}
	if len(c.Endpoints) != len(want) {
		t.Fatalf("expected %d endpoints, got %+v", len(want), c.Endpoints)
	}
	for _, ep := range c.Endpoints {
		k := ep.Method + " " + ep.Path
		if !want[k] {
			t.Fatalf("unexpected endpoint %s", k)
		}
	}
}

func TestExpressChainedRouteMethods(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "chained.js"), []byte(`
const express = require('express');
const app = express();
const router = express.Router();

app.route('/items')
  .get((req, res) => {
    const { page } = req.query;
    res.json({ items: [], page });
  })
  .post((req, res) => {
    const { name } = req.body;
    res.json({ name });
  });

router.route('/:id')
  .get((req, res) => {
    res.json({ id: req.params.id });
  })
  .delete((req, res) => {
    res.json({ ok: true });
  });

app.use('/api/v1/users', router);
`), 0o644)

	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, ep := range c.Endpoints {
		got[ep.Method+" "+ep.Path] = true
	}
	want := []string{
		"GET /items",
		"POST /items",
		"GET /api/v1/users/{id}",
		"DELETE /api/v1/users/{id}",
	}
	for _, w := range want {
		if !got[w] {
			t.Fatalf("missing %s in %v", w, got)
		}
	}
}

func TestExpressAllRouteMatchesConcreteDocMethods(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "all.js"), []byte(`
const express = require('express');
const app = express();
const router = express.Router();

app.all('/ping', (req, res) => {
  res.json({ ok: true });
});

app.get('/health', (req, res) => {
  res.json({ status: 'up' });
});

router.all('/echo', (req, res) => {
  res.json({ ok: true });
});

app.use('/api', router);
`), 0o644)

	code, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	doc := &ir.Contract{
		Endpoints: []ir.Endpoint{
			{Method: "GET", Path: "/ping", Responses: map[string]*ir.Schema{"200": {Type: "object", Properties: map[string]*ir.Schema{"ok": {Type: "boolean"}}}}},
			{Method: "POST", Path: "/ping", Responses: map[string]*ir.Schema{"200": {Type: "object", Properties: map[string]*ir.Schema{"ok": {Type: "boolean"}}}}},
			{Method: "GET", Path: "/health", Responses: map[string]*ir.Schema{"200": {Type: "object", Properties: map[string]*ir.Schema{"status": {Type: "string"}}}}},
			{Method: "POST", Path: "/api/echo", Responses: map[string]*ir.Schema{"200": {Type: "object", Properties: map[string]*ir.Schema{"ok": {Type: "boolean"}}}}},
		},
	}
	rep := diff.Compare(code, doc)
	if rep.ZombieCount != 0 || rep.WarningCount != 0 || rep.BreakingCount != 0 {
		t.Fatalf("expected 0 drifts when app.all/router.all matches doc concrete methods, got %+v", rep.Endpoints)
	}
}

func TestMiddlewareAndMultipleRouterMounts(t *testing.T) {
	dir := t.TempDir()
	for file, src := range map[string]string{
		"app.js": `import usersRouter from './users';
const auth = (req,res,next) => next();
app.use('/api/users', auth, usersRouter);
app.use('/v1', log('a,b', hidden), r1, /* middleware */ auth, r2);
app.use('/v2', (req,res,next) => { next(); }, [r1, r2]);
r1.get('/about', about);
r2.route('/ping').get(ping);
hidden.get('/health', health);`,
		"users.js": `router.get('/', all);
router.get('/:id', one);
export default router;`,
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
		want := map[string]bool{"/api/users": true, "/api/users/{id}": true}
		if changed != "users.js" {
			for _, p := range []string{"/health", "/v1/about", "/v1/ping", "/v2/about", "/v2/ping"} {
				want[p] = true
			}
		}
		for _, ep := range c.Endpoints {
			if !want[ep.Path] {
				t.Errorf("%q unexpected %s", changed, ep.Path)
			}
			delete(want, ep.Path)
		}
		if len(want) != 0 {
			t.Errorf("%q missing %v", changed, want)
		}
	}
}

func TestExpressComplexTemplates(t *testing.T) {
	dir := t.TempDir()
	src := `app.get('/users/:id?', optional);
app.get('/users', listUsers);
app.route('/orders/:id(\\d{2,5})').get(getOrder).delete(deleteOrder);
app.get('/files/*filepath', file);
app.get('/docs/{*path}', docs);
app.get('/star/*', star);
app.get('/mix/:splat/*', mixed);
app.get('/group{/*rest}', group);
app.get('/people{/:id}', people);
app.get('/assets/:file{.:ext}', assets);
app.use('/teams/:team?', api);
api.get('/items/:id', items);`
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"GET /people": "people", "GET /people/{id}": "people",
		"GET /assets/{file}": "assets", "GET /assets/{file}.{ext}": "assets",
		"GET /users": "listUsers", "GET /users/{id}": "optional",
		"GET /orders/{id}": "getOrder", "DELETE /orders/{id}": "deleteOrder",
		"GET /files/{filepath}": "file", "GET /docs/{path}": "docs",
		"GET /mix/{splat}/{splat2}": "mixed",
		"GET /star/{splat}":         "star", "GET /group": "group", "GET /group/{rest}": "group",
		"GET /teams/{team}/items/{id}": "items", "GET /teams/items/{id}": "items",
	}
	for _, ep := range c.Endpoints {
		key := ep.Method + " " + ep.Path
		handler, ok := want[key]
		if !ok || ep.MethodName != handler {
			t.Errorf("bad endpoint %s %q, want %q", key, ep.MethodName, handler)
		}
		names := ir.PathParamNames(ep.Path)
		if len(ep.Parameters) != len(names) {
			t.Errorf("%s: %v", key, ep.Parameters)
			continue
		}
		for i, p := range ep.Parameters {
			if p.In != "path" || !p.Required || p.Name != names[i] {
				t.Errorf("bad param %+v", p)
			}
			if ep.Path == "/orders/{id}" && p.Schema.Pattern != `\d{2,5}` {
				t.Errorf("bad pattern %+v", p.Schema)
			}
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Errorf("missing %v", want)
	}
}
