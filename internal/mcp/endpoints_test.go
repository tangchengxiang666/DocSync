package mcp

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestListEndpointsSearchAndPaging(t *testing.T) {
	src, _ := demoPaths(t)
	args := map[string]any{"src": src, "method": "post", "keyword": "REPORTcontroller", "page_size": 1}
	var page endpointPage
	text := successfulRead(t, "list_api_endpoints", args, &page)
	if page.Total != 2 || page.Page != 1 || page.PageSize != 1 || !page.HasMore || len(page.Endpoints) != 1 {
		t.Fatal(text)
	}
	first := page.Endpoints[0]
	if first.Method != "POST" || first.Path != "/social/report/export" || first.Controller != "ReportController" ||
		first.MethodName != "export" || first.Line <= 0 || !strings.HasSuffix(first.SourceFile, "ReportController.java") {
		t.Fatal(text)
	}
	args["page"] = 2
	text = successfulRead(t, "list_api_endpoints", args, &page)
	if page.HasMore || page.Endpoints[0].Path != "/social/report/page" {
		t.Fatal(text)
	}
	args["page"] = math.MaxInt
	text = successfulRead(t, "list_api_endpoints", args, &page)
	if page.Total != 2 || page.HasMore || len(page.Endpoints) != 0 || page.Endpoints == nil {
		t.Fatal(text)
	}
	args = map[string]any{"src": src, "keyword": "GETBYID"}
	text = successfulRead(t, "list_api_endpoints", args, &page)
	if page.Total != 1 || page.PageSize != 20 || page.Endpoints[0].Path != "/social/report/{id}" {
		t.Fatal(text)
	}
	args["keyword"] = "no-such-endpoint"
	text = successfulRead(t, "list_api_endpoints", args, &page)
	if page.Total != 0 || page.Endpoints == nil || len(page.Endpoints) != 0 {
		t.Fatal(text)
	}
}

func TestGetAPIDetailNestedBodyAndPath(t *testing.T) {
	src, _ := demoPaths(t)
	args := map[string]any{"src": src, "method": "post", "path": "/social/report/page/"}
	var detail endpointDetail
	text := successfulRead(t, "get_api_detail", args, &detail)
	if detail.MethodName != "page" || detail.RequestBody == nil || detail.RequestBody.ContentType != "application/json" ||
		detail.RequestBody.Required == nil || !*detail.RequestBody.Required || detail.RequestBody.Schema["x-schema-name"] != "PageQueryDTO" ||
		!strings.Contains(text, "ReportPageVO") || strings.Contains(text, "$ref") || detail.Parameters == nil {
		t.Fatal(text)
	}
	var sample struct {
		Examples struct {
			RequestBody map[string]any
			Responses   map[string]struct {
				Data struct{ List []map[string]any }
			}
		}
	}
	if err := json.Unmarshal([]byte(text), &sample); err != nil {
		t.Fatal(err)
	}
	items := sample.Examples.Responses["200"].Data.List
	if sample.Examples.RequestBody["pageNo"] != float64(0) || len(items) != 1 || items[0]["auditorAvatarId"] == nil {
		t.Fatal(text)
	}
	for _, path := range []string{"/social/report/{id}", "/social/report/{other}", "/social/report/42"} {
		var get endpointDetail
		text = successfulRead(t, "get_api_detail", map[string]any{"src": src, "method": "GET", "path": path}, &get)
		if get.Path != "/social/report/{id}" || get.RequestBody != nil || len(get.Parameters) != 1 ||
			get.Parameters[0].(map[string]any)["required"] != true || get.Examples.Parameters["path"]["id"] != float64(0) {
			t.Fatal(text)
		}
	}
	var export endpointDetail
	args["path"] = "/social/report/export"
	text = successfulRead(t, "get_api_detail", args, &export)
	if len(export.Responses) != 0 || len(export.Examples.Responses) != 0 {
		t.Fatalf("invented response for void: %s", text)
	}
}

func TestEndpointAnnotationsAndFileScope(t *testing.T) {
	dir := t.TempDir()
	cfg := writeFixture(t, dir, ".docsyncrc.yaml", "src: ./src\nparser: spring-boot\napifox_project: offline\n")
	writeFixture(t, dir, "src/LoginRequest.java", `package demo;
public class LoginRequest {
    @NotNull
    @Schema(description = "用户编号", example = "42")
    private Long userId;
}
`)
	writeFixture(t, dir, "src/AuthController.java", `package demo;
@RestController
public class AuthController {
    @Operation(summary = "用户登录")
    @PostMapping("/login")
    public LoginRequest login(@RequestHeader("X-Tenant") String tenant, @RequestParam(required=false) String mode, @RequestBody(required=false) LoginRequest req) {
        return req;
    }
}
`)
	putController(t, filepath.Join(dir, "src"), "/unrelated")
	var page endpointPage
	args := map[string]any{"config": cfg, "files": []string{"AuthController.java"}}
	text := successfulRead(t, "list_api_endpoints", args, &page)
	if page.Total != 1 || page.Endpoints[0].Name != "用户登录" || page.Endpoints[0].Summary != "用户登录" {
		t.Fatal(text)
	}
	args["keyword"] = "登录"
	successfulRead(t, "list_api_endpoints", args, &page)
	if page.Total != 1 {
		t.Fatal("did not search summary")
	}
	delete(args, "keyword")
	args["method"], args["path"] = "POST", "/login"
	var d endpointDetail
	text = successfulRead(t, "get_api_detail", args, &d)
	if d.RequestBody == nil || d.RequestBody.Required == nil || *d.RequestBody.Required ||
		!reflect.DeepEqual(d.RequestBody.Schema["required"], []any{"userId"}) || !strings.Contains(text, "用户编号") ||
		d.Examples.RequestBody.(map[string]any)["userId"] != float64(42) ||
		d.Examples.Parameters["header"]["X-Tenant"] == nil || d.Examples.Parameters["query"]["mode"] == nil {
		t.Fatal(text)
	}
}

func TestEndpointHandlerNames(t *testing.T) {
	cases := []struct{ lang, file, code, controller, handler string }{
		{"gin", "routes.go", `package main
import "github.com/gin-gonic/gin"
func setup(r *gin.Engine) { r.GET("/test", findUser) }
func findUser(c *gin.Context) {}
`, "", "findUser"},
		{"fastapi", "main.py", `from fastapi import FastAPI
app = FastAPI()
@app.get("/test")
async def get_user():
    pass
`, "", "get_user"},
		{"flask", "app.py", `from flask import Flask
app = Flask(__name__)
@app.route("/test")
def get_user():
    return {}
`, "", "get_user"},
		{"django", "urls.py", `from django.urls import path
from rest_framework.views import APIView
class UsersView(APIView):
    def get(self, request):
        pass
urlpatterns = [path("test/", UsersView.as_view())]
`, "UsersView", "get"},
		{"nestjs", "users.ts", `@Controller("test")
export class UsersController {
    @Get()
    async getUser(): Promise<string> { return "ok"; }
}
`, "UsersController", "getUser"},
		{"express", "app.js", `const express = require("express");
const app = express();
app.get("/test", users.lookup);
`, "users", "lookup"},
		{"aspnet", "Users.cs", `[ApiController]
[Route("test")]
public class UsersController : ControllerBase {
    [HttpGet]
    public IActionResult Lookup() { return Ok(); }
}
`, "UsersController", "Lookup"},
	}
	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			dir := t.TempDir()
			writeFixture(t, dir, tc.file, tc.code)
			var d endpointDetail
			text := successfulRead(t, "get_api_detail", map[string]any{"lang": tc.lang, "src": dir, "path": "/test", "method": "GET"}, &d)
			if d.Controller != tc.controller || d.MethodName != tc.handler || d.Line < 1 || !strings.HasSuffix(d.SourceFile, tc.file) {
				t.Fatal(text)
			}
		})
	}
}

func TestEndpointMatchingAndAmbiguity(t *testing.T) {
	eps := []ir.Endpoint{
		{Method: "GET", Path: "/users/{id}"},
		{Method: "GET", Path: "/users/me"},
		{Method: "GET", Path: "/users/{name}"},
		{Method: "ALL", Path: "/public"},
		{Method: "POST", Path: "/public"},
	}
	for _, test := range []struct {
		method, path string
		index        int
	}{
		{"GET", "/users/me", 1}, {"GET", "/users/{id}", 0}, {"GET", "/users/{name}", 2}, {"GET", "/public", 3}, {"POST", "/public", 4},
	} {
		match, err := findEndpoint(eps, test.method, test.path)
		if err != nil || match != &eps[test.index] {
			t.Fatalf("%+v: %v %v", test, match, err)
		}
	}
	if _, err := findEndpoint(eps, "GET", "/users/42"); err == nil || !strings.Contains(err.Error(), "narrow") {
		t.Fatalf("ambiguous route: %v", err)
	}
	dir := t.TempDir()
	for _, name := range []string{"First", "Second"} {
		writeFixture(t, dir, name+".java", fmt.Sprintf("@RestController\nclass %s {\n @GetMapping(\"/shared\")\n public String action() { return \"\"; }\n}\n", name))
	}
	args := map[string]any{"src": dir, "method": "GET", "path": "/shared"}
	if r := runReadTool(t, defaultProtocolVersion, "get_api_detail", args); !r.IsError {
		t.Fatalf("ambiguous lookup: %s", r.Content[0].Text)
	}
	args["files"] = []string{"First.java"}
	var d endpointDetail
	successfulRead(t, "get_api_detail", args, &d)
	if d.Controller != "First" {
		t.Fatalf("wrong controller: %+v", d)
	}
}

func TestEndpointToolsErrorsAndLegacy(t *testing.T) {
	src, _ := demoPaths(t)
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"list_api_endpoints", map[string]any{"page": 0}},
		{"list_api_endpoints", map[string]any{"page_size": -1}},
		{"list_api_endpoints", map[string]any{"page_size": 101}},
		{"list_api_endpoints", map[string]any{"page": "two"}},
		{"list_api_endpoints", map[string]any{"method": "UNKNOWN"}},
		{"list_api_endpoints", map[string]any{"spec_url": "https://example.com"}},
		{"get_api_detail", map[string]any{"method": "GET"}},
		{"get_api_detail", map[string]any{"path": "/social/report/page"}},
		{"get_api_detail", map[string]any{"method": "GET", "path": "invalid"}},
		{"get_api_detail", map[string]any{"method": "GET", "path": "/missing"}},
		{"get_api_detail", map[string]any{"method": "GET", "path": "/social/report/export"}},
		{"get_api_detail", map[string]any{"method": "GET", "path": "/foo?x=y"}},
		{"get_api_detail", map[string]any{"method": "GET", "path": "/foo", "dry_run": false}},
	} {
		tc.args["src"] = src
		r := runReadTool(t, defaultProtocolVersion, tc.name, tc.args)
		if !r.IsError || len(r.Structured) != 0 {
			t.Errorf("expected tool error for %s %v", tc.name, tc.args)
		}
	}
	for _, name := range []string{"list_api_endpoints", "get_api_detail"} {
		args := map[string]any{"src": src, "method": "POST"}
		if name == "get_api_detail" {
			args["path"] = "/social/report/page"
		}
		r := runReadTool(t, "2025-03-26", name, args)
		if r.IsError || !json.Valid([]byte(r.Content[0].Text)) {
			t.Fatal(r.Content[0].Text)
		}
	}
}

func TestEndpointDetailRecursiveModel(t *testing.T) {
	node := &ir.Schema{Type: "object", Name: "Node", Properties: map[string]*ir.Schema{
		"state": {Type: "string", Enum: []string{"active", "disabled"}},
	}}
	node.Properties["children"] = &ir.Schema{Type: "array", Items: node}
	data, err := json.Marshal(describeEndpoint(ir.Endpoint{RequestBody: node}))
	if err != nil || !strings.Contains(string(data), `"children":[null]`) || !strings.Contains(string(data), `"state":"active"`) {
		t.Fatalf("recursive example: %v %s", err, data)
	}
}
