package eval

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser"
)

type evalCase struct {
	name             string
	lang             string
	files            map[string]string
	spec             string
	expectedRoutes   []string // "METHOD /path"
	expectedDrifts   []string // "METHOD /path:changeType:path"
}

type metrics struct {
	tp, fp, fn int
}

func (m metrics) precision() float64 {
	if m.tp+m.fp == 0 {
		return 1.0
	}
	return float64(m.tp) / float64(m.tp+m.fp)
}

func (m metrics) recall() float64 {
	if m.tp+m.fn == 0 {
		return 1.0
	}
	return float64(m.tp) / float64(m.tp+m.fn)
}

func (m metrics) f1() float64 {
	p, r := m.precision(), m.recall()
	if p+r == 0 {
		return 0
	}
	return 2 * p * r / (p + r)
}

func scoreSet(actual, expected []string) metrics {
	exp := map[string]bool{}
	for _, s := range expected {
		exp[s] = true
	}
	act := map[string]bool{}
	for _, s := range actual {
		act[s] = true
	}
	var m metrics
	for s := range act {
		if exp[s] {
			m.tp++
		} else {
			m.fp++
		}
	}
	for s := range exp {
		if !act[s] {
			m.fn++
		}
	}
	return m
}

func TestAccuracyBenchmark(t *testing.T) {
	cases := []evalCase{
		{
			name: "Spring Boot (Java + Meta-Ann + ConstRoute)",
			lang: "spring-boot",
			files: map[string]string{
				"ApiConst.java": `package demo;
public class ApiConst { public static final String USERS = "/users"; }`,
				"AdminApi.java": `package demo;
@RestController
@RequestMapping("/api/admin")
public @interface AdminApi {}`,
				"UserController.java": `package demo;
@AdminApi
public class UserController {
    @GetMapping(ApiConst.USERS + "/{id}")
    public UserResp getUser(@PathVariable Long id) { return null; }

    @PostMapping(ApiConst.USERS)
    public UserResp createUser(@RequestBody CreateReq req) { return null; }
}
class CreateReq {
    @JsonProperty("user_name")
    public String userName;
    @JsonIgnore
    public String internalSecret;
}
class UserResp {
    public Long id;
    public String name;
}`,
			},
			spec: `{
  "openapi": "3.0.3",
  "info": {"title": "Spring Eval", "version": "1.0"},
  "paths": {
    "/api/admin/users/{id}": {
      "get": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer", "format": "int64"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"id": {"type": "integer"}, "name": {"type": "string"}}}}}}}
      }
    },
    "/api/admin/users": {
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"user_name": {"type": "integer"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"id": {"type": "integer"}, "name": {"type": "string"}}}}}}}
      }
    }
  }
}`,
			expectedRoutes: []string{"GET /api/admin/users/{id}", "POST /api/admin/users"},
			expectedDrifts: []string{"POST /api/admin/users:type_changed:requestBody.user_name"},
		},
		{
			name: "Spring Boot (Kotlin + DataClass)",
			lang: "spring-boot",
			files: map[string]string{
				"OrderController.kt": `package demo
import org.springframework.web.bind.annotation.*
data class OrderDto(val id: Long, val amount: Double)
@RestController
@RequestMapping("/kt/orders")
class OrderController {
    @GetMapping("/{id}")
    fun get(@PathVariable id: Long): OrderDto = TODO()
}`,
			},
			spec: `{
  "openapi": "3.1.0",
  "info": {"title": "Kotlin Eval", "version": "1.0"},
  "paths": {
    "/kt/orders/{id}": {
      "get": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"id": {"type": "integer"}, "amount": {"type": "string"}}}}}}}
      }
    }
  }
}`,
			expectedRoutes: []string{"GET /kt/orders/{id}"},
			expectedDrifts: []string{"GET /kt/orders/{id}:type_changed:response.200.amount"},
		},
		{
			name: "Gin (Go AST)",
			lang: "gin",
			files: map[string]string{
				"main.go": `package main
import "github.com/gin-gonic/gin"
type ItemReq struct { Title string ` + "`json:\"title\"`" + ` }
func createItem(c *gin.Context) {
	var req ItemReq
	_ = c.ShouldBindJSON(&req)
}
func getItem(c *gin.Context) { _ = c.Param("id") }
func main() {
	r := gin.Default()
	v1 := r.Group("/v1")
	v1.GET("/items/:id", getItem)
	v1.POST("/items", createItem)
}`,
			},
			spec: `{
  "openapi": "3.0.3",
  "info": {"title": "Gin Eval", "version": "1.0"},
  "paths": {
    "/v1/items/{id}": {
      "get": {"parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}}
    },
    "/v1/items": {
      "post": {"requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"title": {"type": "integer"}}}}}}, "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}}
    }
  }
}`,
			expectedRoutes: []string{"GET /v1/items/{id}", "POST /v1/items"},
			expectedDrifts: []string{"POST /v1/items:type_changed:requestBody.title"},
		},
		{
			name: "FastAPI (Python + OAS 3.1)",
			lang: "fastapi",
			files: map[string]string{
				"app.py": `from fastapi import FastAPI
from pydantic import BaseModel

app = FastAPI()

class UserIn(BaseModel):
    email: str

@app.post("/py/users")
def create_user(user: UserIn):
    return {"ok": True}
`,
			},
			spec: `{
  "openapi": "3.1.0",
  "info": {"title": "FastAPI Eval", "version": "1.0"},
  "paths": {
    "/py/users": {
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "required": ["email"], "properties": {"email": {"type": ["integer", "null"]}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    }
  }
}`,
			expectedRoutes: []string{"POST /py/users"},
			expectedDrifts: []string{"POST /py/users:type_changed:requestBody.email"},
		},
		{
			name: "Flask (Python Blueprint)",
			lang: "flask",
			files: map[string]string{
				"routes.py": `from flask import Blueprint, request
bp = Blueprint('tasks', __name__, url_prefix='/flask/tasks')

@bp.route('/<int:task_id>', methods=['GET'])
def get_task(task_id):
    return {}
`,
			},
			spec: `{
  "openapi": "3.0.3",
  "info": {"title": "Flask Eval", "version": "1.0"},
  "paths": {
    "/flask/tasks/{task_id}": {
      "get": {
        "parameters": [{"name": "task_id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    }
  }
}`,
			expectedRoutes: []string{"GET /flask/tasks/{task_id}"},
			expectedDrifts: []string{"GET /flask/tasks/{task_id}:type_changed:path.task_id"},
		},
		{
			name: "Express (TS + Swagger 2.0)",
			lang: "express",
			files: map[string]string{
				"app.ts": `import express from 'express';
import prodRouter from './products';
const app = express();
app.use('/products', prodRouter);`,
				"products.ts": `import { Router } from 'express';
const router = Router();
router.get('/:id', (req, res) => { res.json({}); });
router.post('/', (req, res) => { const { sku } = req.body; res.json({ sku }); });
export default router;`,
			},
			spec: `{
  "swagger": "2.0",
  "paths": {
    "/products/{id}": {
      "get": {
        "parameters": [{"name": "id", "in": "path", "required": true, "type": "string"}],
        "responses": {"200": {"description": "OK", "schema": {"type": "object"}}}
      }
    }
  }
}`,
			expectedRoutes: []string{"GET /products/{id}", "POST /products"},
			expectedDrifts: []string{"POST /products:missing_in_doc:endpoint"},
		},
	}

	var totalRoute, totalDrift metrics
	var sb strings.Builder
	sb.WriteString("\n| Suite | Route P/R/F1 | Drift P/R/F1 |\n|---|---|---|\n")

	for _, tc := range cases {
		dir := t.TempDir()
		for rel, content := range tc.files {
			full := filepath.Join(dir, rel)
			_ = os.MkdirAll(filepath.Dir(full), 0o755)
			if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatalf("%s: write %s: %v", tc.name, rel, err)
			}
		}
		p, _, err := parser.Resolve(tc.lang, dir)
		if err != nil {
			t.Fatalf("%s: resolve parser: %v", tc.name, err)
		}
		code, err := p.Parse(dir)
		if err != nil {
			t.Fatalf("%s: parse: %v", tc.name, err)
		}
		doc, err := openapi.LoadBytes([]byte(tc.spec), true)
		if err != nil {
			t.Fatalf("%s: load spec: %v", tc.name, err)
		}

		var actualRoutes []string
		for _, ep := range code.Endpoints {
			actualRoutes = append(actualRoutes, ep.Method+" "+ir.NormalizeHTTPPath(ep.Path))
		}
		rm := scoreSet(actualRoutes, tc.expectedRoutes)

		rep := diff.Compare(code, doc)
		var actualDrifts []string
		for _, ed := range rep.Endpoints {
			for _, it := range ed.Items {
				actualDrifts = append(actualDrifts, fmt.Sprintf("%s %s:%s:%s", ed.Method, ir.NormalizeHTTPPath(ed.Path), it.ChangeType, it.Path))
			}
		}
		dm := scoreSet(actualDrifts, tc.expectedDrifts)

		totalRoute.tp += rm.tp
		totalRoute.fp += rm.fp
		totalRoute.fn += rm.fn
		totalDrift.tp += dm.tp
		totalDrift.fp += dm.fp
		totalDrift.fn += dm.fn

		sb.WriteString(fmt.Sprintf("| %s | %.2f / %.2f / %.2f | %.2f / %.2f / %.2f |\n",
			tc.name, rm.precision(), rm.recall(), rm.f1(), dm.precision(), dm.recall(), dm.f1()))

		if rm.f1() < 0.95 {
			t.Errorf("%s: route F1=%.2f < 0.95 (actual=%v expected=%v)", tc.name, rm.f1(), actualRoutes, tc.expectedRoutes)
		}
		if dm.f1() < 0.95 {
			t.Errorf("%s: drift F1=%.2f < 0.95 (actual=%v expected=%v)", tc.name, dm.f1(), actualDrifts, tc.expectedDrifts)
		}
	}

	sb.WriteString(fmt.Sprintf("| **Overall (Micro)** | **%.2f / %.2f / %.2f** | **%.2f / %.2f / %.2f** |\n",
		totalRoute.precision(), totalRoute.recall(), totalRoute.f1(),
		totalDrift.precision(), totalDrift.recall(), totalDrift.f1()))
	t.Log(sb.String())
}
