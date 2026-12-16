package springboot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMetaAnnotationExpansion(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "AdminApi.java"), []byte(`
package demo;
@RestController
@RequestMapping("/api/admin")
public @interface AdminApi {}
`), 0o644)

	_ = os.WriteFile(filepath.Join(dir, "AdminPost.java"), []byte(`
package demo;
@PostMapping
public @interface AdminPost {
    String value() default "";
}
`), 0o644)

	_ = os.WriteFile(filepath.Join(dir, "UserAdminController.java"), []byte(`
package demo;
@AdminApi("/users")
public class UserAdminController {
    @AdminPost("/create")
    public UserResp create(@RequestBody UserReq req) { return null; }
}
class UserReq { public String name; }
class UserResp { public Long id; }
`), 0o644)

	c, err := New().Parse(dir)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("expected 1 endpoint via meta-annotation, got %d (%+v)", len(c.Endpoints), c.Endpoints)
	}
	ep := c.Endpoints[0]
	if ep.Method != "POST" || ep.Path != "/api/admin/users/create" {
		t.Fatalf("expected POST /api/admin/users/create, got %s %s", ep.Method, ep.Path)
	}
	if ep.RequestBody == nil || ep.RequestBody.Properties["name"] == nil {
		t.Fatalf("expected requestBody.name, got %+v", ep.RequestBody)
	}
}

func TestKotlinSpringBootSupport(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "BookController.kt"), []byte(`
package com.example.book

import org.springframework.web.bind.annotation.*

enum class BookStatus {
    AVAILABLE,
    BORROWED
}

data class CreateBookReq(
    @field:NotBlank
    @field:Schema(description = "书名", example = "Clean Code")
    val title: String,
    val status: BookStatus
)

data class BookResp(
    val id: Long,
    val title: String
)

@RestController
@RequestMapping("/api/books")
class BookController {
    @PostMapping
    fun create(@RequestBody req: CreateBookReq): BookResp {
        TODO()
    }

    @GetMapping("/{id}")
    fun getById(@PathVariable id: Long): BookResp = TODO()
}
`), 0o644)

	c, err := New().Parse(dir)
	if err != nil {
		t.Fatalf("Parse Kotlin failed: %v", err)
	}
	if len(c.Endpoints) != 2 {
		t.Fatalf("expected 2 Kotlin endpoints, got %d (%+v)", len(c.Endpoints), c.Endpoints)
	}
	for _, ep := range c.Endpoints {
		switch ep.Method + " " + ep.Path {
		case "POST /api/books":
			if ep.RequestBody == nil || ep.RequestBody.Properties["title"] == nil {
				t.Fatalf("expected title in CreateBookReq, got %+v", ep.RequestBody)
			}
			if !ep.RequestBody.Properties["title"].Required || ep.RequestBody.Properties["title"].Example != "Clean Code" {
				t.Fatalf("expected required + example on Kotlin field, got %+v", ep.RequestBody.Properties["title"])
			}
			st := ep.RequestBody.Properties["status"]
			if st == nil || len(st.Enum) != 2 || st.Enum[0] != "AVAILABLE" {
				t.Fatalf("expected enum on Kotlin field, got %+v", st)
			}
		case "GET /api/books/{id}":
			if len(ep.Parameters) != 1 || ep.Parameters[0].Name != "id" || ep.Parameters[0].Schema.Type != "integer" {
				t.Fatalf("expected path param id:integer, got %+v", ep.Parameters)
			}
			if ep.Responses["200"] == nil || ep.Responses["200"].Properties["id"] == nil {
				t.Fatalf("expected BookResp response, got %+v", ep.Responses)
			}
		default:
			t.Fatalf("unexpected endpoint %s %s", ep.Method, ep.Path)
		}
	}
}
