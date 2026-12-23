package express

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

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



