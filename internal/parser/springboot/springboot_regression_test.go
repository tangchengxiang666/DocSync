package springboot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseWildcardAndVarargs(t *testing.T) {
	src := `package p;
class C {
  void m(List<? extends String> a, int... flags) {}
}`
	main, _, err := ParseFile(src, "p")
	if err != nil || main == nil {
		t.Fatal(err)
	}
	if len(main.Methods) != 1 || len(main.Methods[0].Params) != 2 {
		t.Fatalf("params %+v", main.Methods)
	}
	if main.Methods[0].Params[1].Type.ArrayDims < 1 {
		t.Fatalf("expected varargs dims, got %+v", main.Methods[0].Params[1].Type)
	}
}

func TestImportsOnTypeDecl(t *testing.T) {
	src := `package com.foo;
import com.bar.UserDTO;
import com.bar.*;
public class X {}`
	main, _, err := ParseFile(src, "")
	if err != nil || main == nil {
		t.Fatal(err)
	}
	if main.Imports["UserDTO"] != "com.bar.UserDTO" {
		t.Fatalf("imports %#v", main.Imports)
	}
	if len(main.StarImports) != 1 || main.StarImports[0] != "com.bar" {
		t.Fatalf("star %#v", main.StarImports)
	}
}

func TestAnnotationArrayPaths(t *testing.T) {
	ann := Annotation{Args: map[string]string{"": `{"/a","/b"}`}}
	paths := annPaths(ann)
	if len(paths) != 2 {
		t.Fatalf("%v", paths)
	}
}

func TestBareListNoInfiniteArray(t *testing.T) {
	r := NewResolver()
	sch := r.JavaTypeToSchema(JavaType{Name: "List"}, "", nil, nil, nil, 0)
	if sch.Type != "array" || sch.Items == nil || sch.Items.Type != "any" {
		t.Fatalf("%+v", sch)
	}
}

func TestLexerCharAndTextBlock(t *testing.T) {
	lex := NewLexer(`char c = '\''; String s = """line\n""";`)
	gotString := false
	for i := 0; i < 30; i++ {
		tok := lex.Next()
		if tok.Kind == TokenEOF {
			break
		}
		if tok.Kind == TokenString {
			gotString = true
		}
	}
	if !gotString {
		t.Fatal("expected string/char literals as TokenString")
	}
}

func TestUnclosedBlockComment(t *testing.T) {
	lex := NewLexer("int x; /* unclosed")
	for {
		tok := lex.Next()
		if tok.Kind == TokenEOF {
			return
		}
		if tok.Lex == "/" {
			t.Fatal("unexpected leftover from comment")
		}
	}
}

func TestMappingMethodsArray(t *testing.T) {
	methods := mappingHTTPMethods("RequestMapping", map[string]string{
		"method": "{RequestMethod.GET,RequestMethod.POST}",
	})
	if len(methods) != 2 || methods[0] != "GET" || methods[1] != "POST" {
		t.Fatalf("%v", methods)
	}
}

func TestSubstitutePreservesArrayDims(t *testing.T) {
	subst := map[string]JavaType{"T": {Name: "String", ArrayDims: 1}}
	out := substituteType(JavaType{Name: "T"}, subst)
	if out.ArrayDims != 1 || out.Name != "String" {
		t.Fatalf("%+v", out)
	}
}

func TestParseDoesNotHangOnMalformedGenerics(t *testing.T) {
	src := `class Bad { void m(List<? extends Map<String, ? super Object>> x) { } }`
	done := make(chan struct{})
	go func() {
		_, _, _ = ParseFile(src, "")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("parse hung")
	}
}

func TestRecordFields(t *testing.T) {
	src := `package p; public record Point(int x, int y) {}`
	main, _, err := ParseFile(src, "")
	if err != nil || main == nil {
		t.Fatal(err)
	}
	if len(main.Fields) != 2 {
		t.Fatalf("fields %d", len(main.Fields))
	}
}

func TestRecordAnnotatedComponents(t *testing.T) {
	src := `package p;
import jakarta.validation.constraints.NotBlank;
public record User(@NotBlank String name, @NotNull Long id) {}`
	done := make(chan struct{})
	go func() {
		_, _, _ = ParseFile(src, "")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("record parse hung")
	}
	main, _, err := ParseFile(`package p;
public record User(@NotBlank @Schema(requiredMode=REQUIRED) String name, Long id) {}`, "")
	if err != nil || main == nil || len(main.Fields) != 2 {
		t.Fatalf("err=%v fields=%d", err, len(main.Fields))
	}
	if len(main.Fields[0].Anns) == 0 {
		t.Fatalf("expected annotations on record component")
	}
}

func TestConstructorAndThrowsParsing(t *testing.T) {
	src := `package p;
public class Foo {
  Foo() throws IOException {}
  interface Inner {}
  void run() throws java.io.IOException;
}`
	main, _, err := ParseFile(src, "p")
	if err != nil || main == nil {
		t.Fatal(err)
	}
	if len(main.Methods) < 1 {
		t.Fatalf("methods %d", len(main.Methods))
	}
}

func TestCrossPackageNestedDTO(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "com", "other")
	demo := filepath.Join(dir, "com", "demo")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(demo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "UserDTO.java"), []byte(`package com.other;
public class UserDTO { private String nick; public String getNick(){return nick;} }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "Profile.java"), []byte(`package com.other; public class Profile { private String bio; }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(demo, "Wrap.java"), []byte(`package com.demo;
import com.other.UserDTO;
public class Wrap { private UserDTO user; public UserDTO getUser(){return user;} }`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := NewResolver()
	if err := r.ScanDir(dir); err != nil {
		t.Fatal(err)
	}
	sch := r.JavaTypeToSchema(JavaType{Name: "Wrap"}, "com.demo", map[string]string{"UserDTO": "com.other.UserDTO"}, nil, nil, 0)
	if sch.Properties["user"] == nil || sch.Properties["user"].Properties["nick"] == nil {
		t.Fatalf("%+v", sch)
	}
	if err := os.WriteFile(filepath.Join(demo, "Outer.java"), []byte(`package com.demo;
import com.other.Profile;
public class Outer { private Profile profile; }`), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = r.ScanDir(dir)
	sch2 := r.JavaTypeToSchema(JavaType{Name: "Outer"}, "com.demo", nil, nil, nil, 0)
	if sch2.Properties["profile"] == nil || sch2.Properties["profile"].Properties["bio"] == nil {
		t.Fatalf("%+v", sch2)
	}
}

func TestParseAnnotationNestedParens(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "X.java")
	src := `package p;
public class X {
  @RequestMapping(path = prefix(suffix("a")))
  public void m() {}
}`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	main, _, err := ParseFile(src, "p")
	if err != nil || main == nil {
		t.Fatalf("err=%v main=%v", err, main)
	}
	if len(main.Methods) == 0 || main.Methods[0].Anns[0].Args["path"] == "" {
		t.Fatalf("%+v", main.Methods)
	}
}

func TestParseAnnotationUnclosedAtEOF(t *testing.T) {
	lex := NewLexer(`@Ann(v = foo(bar`)
	toks := []Token{}
	for {
		t := lex.Next()
		toks = append(toks, t)
		if t.Kind == TokenEOF {
			break
		}
	}
	p := &astParser{toks: toks, pos: 0}
	p.next() // @
	p.next() // Ann
	p.next() // (
	val := p.parseAnnotationValue()
	if val == "" || !strings.Contains(val, "foo") {
		t.Fatalf("val=%q", val)
	}
}

func TestEnumSchemaIsString(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Color.java")
	if err := os.WriteFile(path, []byte(`package p; public enum Color { RED, BLUE }`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := NewResolver()
	if err := r.ScanDir(dir); err != nil {
		t.Fatal(err)
	}
	sch := r.JavaTypeToSchema(JavaType{Name: "Color"}, "p", nil, nil, nil, 0)
	if sch.Type != "string" {
		t.Fatalf("%+v", sch)
	}
}

func TestFullyQualifiedAnnotations(t *testing.T) {
	dir := t.TempDir()
	dtoSrc := `package com.demo;
public class CreateOrderReq {
    @jakarta.validation.constraints.NotBlank
    private String orderNo;
    private Integer amount;
}
`
	ctrlSrc := `package com.demo;
@org.springframework.web.bind.annotation.RestController
@org.springframework.web.bind.annotation.RequestMapping("/api/orders")
public class OrderController {
    @org.springframework.web.bind.annotation.PostMapping("/create")
    public String create(
        @org.springframework.web.bind.annotation.RequestBody @jakarta.validation.Valid CreateOrderReq req,
        @org.springframework.web.bind.annotation.RequestParam(required = true) String source
    ) {
        return "ok";
    }
}
`
	if err := os.WriteFile(filepath.Join(dir, "CreateOrderReq.java"), []byte(dtoSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "OrderController.java"), []byte(ctrlSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("expected 1 endpoint, got %d: %+v", len(c.Endpoints), c.Endpoints)
	}
	ep := c.Endpoints[0]
	if ep.Method != "POST" || ep.Path != "/api/orders/create" {
		t.Fatalf("unexpected endpoint: %s %s", ep.Method, ep.Path)
	}
	if ep.RequestBody == nil || ep.RequestBody.Properties["orderNo"] == nil || ep.RequestBody.Properties["amount"] == nil {
		t.Fatalf("expected request body fields parsed with FQN @RequestBody @Valid, got %+v", ep.RequestBody)
	}
	if !ep.RequestBody.Properties["orderNo"].Required {
		t.Fatalf("expected @jakarta.validation.constraints.NotBlank to mark orderNo required")
	}
	if len(ep.Parameters) != 1 || ep.Parameters[0].Name != "source" || !ep.Parameters[0].Required {
		t.Fatalf("expected FQN @RequestParam source required, got %+v", ep.Parameters)
	}
}

func TestConstrainedPathVariables(t *testing.T) {
	dir := t.TempDir()
	src := `package demo;
@RestController
@RequestMapping("/api/{tenant:[a-z]+}")
public class FilesController {
    @GetMapping("/files/{name:.+}")
    public String get(@PathVariable String tenant, @PathVariable String name) { return name; }
    @GetMapping("/archive/{code:\\d{2,4}}.{ext:[a-z]+}")
    public String archive(@PathVariable String code) { return code; }
}`
	if err := os.WriteFile(filepath.Join(dir, "FilesController.java"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{
		"/api/{tenant}/files/{name}":         {"tenant": "[a-z]+", "name": ".+"},
		"/api/{tenant}/archive/{code}.{ext}": {"tenant": "[a-z]+", "code": `\d{2,4}`, "ext": "[a-z]+"},
	}
	for _, ep := range c.Endpoints {
		params, ok := want[ep.Path]
		if !ok {
			t.Errorf("unexpected %s", ep.Path)
			continue
		}
		for _, p := range ep.Parameters {
			pattern, ok := params[p.Name]
			if !ok || p.In != "path" || !p.Required || p.Schema.Pattern != pattern {
				t.Errorf("%s: %s pattern %q want %q", ep.Path, p.Name, p.Schema.Pattern, pattern)
			}
			delete(params, p.Name)
		}
		if len(params) > 0 {
			t.Errorf("missing parameters %v", params)
		}
		delete(want, ep.Path)
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
}

func TestCatchAllPathVariable(t *testing.T) {
	dir := t.TempDir()
	src := `@RestController
@RequestMapping("/api")
public class FileController {
    @GetMapping("/files/{*path}")
    public String get(@PathVariable("path") String path) { return path; }
    @GetMapping("/download/{*rest}")
    public String download() { return ""; }
}`
	if err := os.WriteFile(filepath.Join(dir, "FileController.java"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil || len(c.Endpoints) != 2 {
		t.Fatalf("%+v %v", c, err)
	}
	want := map[string]string{"/api/files/{path}": "path", "/api/download/{rest}": "rest"}
	for _, ep := range c.Endpoints {
		if len(ep.Parameters) != 1 || ep.Parameters[0].Name != want[ep.Path] || !ep.Parameters[0].Required || ep.Parameters[0].In != "path" {
			t.Errorf("bad endpoint %+v", ep)
		}
	}
}

func TestModelAttributeBinding(t *testing.T) {
	dir := t.TempDir()
	src := `package demo;
@RestController
public class SearchController {
 @GetMapping("/model")
 public void model(@ModelAttribute SearchQuery search) {}
 @GetMapping("/plain")
 public void plain(SearchQuery search, @RequestParam String sort) {}
 @PostMapping("/post")
 public void post(@ModelAttribute SearchQuery search) {}
 @PostMapping(value="/multi", consumes=MediaType.MULTIPART_FORM_DATA_VALUE)
 public void multi(@ModelAttribute SearchQuery search, @RequestPart MultipartFile file) {}
 @PostMapping("/json")
 public void json(@RequestBody SearchQuery search) {}
 @GetMapping("/ignore")
 public void ignore(@AuthenticationPrincipal SearchQuery user) {}
}
class SearchQuery {
 @NotBlank private String keyword;
 private Integer page;
}`
	if err := os.WriteFile(filepath.Join(dir, "SearchController.java"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil || len(c.Endpoints) != 6 {
		t.Fatalf("%v %+v", err, c)
	}
	for _, ep := range c.Endpoints {
		switch ep.Path {
		case "/model", "/plain":
			ps := ep.Parameters
			if ep.Path == "/plain" {
				if len(ps) != 3 || ps[0].Name != "sort" {
					t.Errorf("explicit parameter: %+v", ps)
					continue
				}
				ps = ps[1:]
			}
			if len(ps) != 2 || ps[0].Name != "keyword" || ps[0].In != "query" || !ps[0].Required || ps[1].Name != "page" || ps[1].Required || ps[1].Schema.Type != "integer" || ep.RequestBody != nil {
				t.Errorf("query %+v", ep)
			}
		case "/post", "/multi":
			if ep.RequestBody == nil || ep.RequestBody.Properties["keyword"] == nil || len(ep.Parameters) > 0 {
				t.Errorf("form %+v", ep)
				continue
			}
			if ep.Path == "/multi" && (ep.RequestContentType != "multipart/form-data" || ep.RequestBody.Properties["file"] == nil) {
				t.Error("multipart")
			}
			if ep.Path == "/post" && ep.RequestContentType != "application/x-www-form-urlencoded" {
				t.Error("form encoding")
			}
		case "/json":
			if ep.RequestBody == nil || ep.RequestContentType != "" || len(ep.Parameters) != 0 {
				t.Errorf("JSON %+v", ep)
			}
		case "/ignore":
			if len(ep.Parameters) != 0 {
				t.Error("principal exposed")
			}
		}
	}
}

func TestOptionalCookieAndFormBinding(t *testing.T) {
	dir := t.TempDir()
	src := `package trial;
import java.util.Optional;
@RestController
public class Trial {
 @GetMapping("/opt")
 public String opt(@RequestParam Optional<String> q, @RequestParam Optional<Integer> page, @CookieValue("sid") String id, @CookieValue(name="user", defaultValue="guest") String who) {return "";}
 @PostMapping("/form")
 public String form(CreateReq req) {return "";}
 @PostMapping(value="/upload",consumes="multipart/form-data")
 public String upload(@RequestParam MultipartFile file, @RequestParam("title") String label, @RequestParam Optional<Integer> count, @RequestHeader String token) {return "";}
 @PostMapping("/query")
 public void query(@RequestParam String title) {}
}
class CreateReq {
 private String name;
 private Integer age;
}`
	if err := os.WriteFile(filepath.Join(dir, "Trial.java"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil || len(c.Endpoints) != 4 {
		t.Fatalf("%v %+v", err, c)
	}
	for _, ep := range c.Endpoints {
		ps := ep.Parameters
		switch ep.Path {
		case "/opt":
			if len(ps) != 4 || ps[0].Schema.Type != "string" || ps[0].Required || ps[1].Schema.Type != "integer" || ps[1].Required || ps[2].Key() != "cookie.sid" || !ps[2].Required || ps[3].Key() != "cookie.user" || ps[3].Required {
				t.Errorf("params %+v", ps)
			}
		case "/form":
			if ep.RequestContentType != "application/x-www-form-urlencoded" || ep.RequestBody == nil || ep.RequestBody.Properties["age"] == nil {
				t.Errorf("form %+v", ep)
			}
		case "/upload":
			if ep.RequestContentType != "multipart/form-data" || ep.RequestBody == nil || len(ps) != 1 || ps[0].In != "header" {
				t.Errorf("multipart %+v", ep)
				continue
			}
			props := ep.RequestBody.Properties
			if props["file"] == nil || props["file"].Format != "binary" || props["title"] == nil || !props["title"].Required || props["count"] == nil || props["count"].Required || props["count"].Type != "integer" {
				t.Errorf("fields %+v", props)
			}
		case "/query":
			if len(ps) != 1 || ps[0].Key() != "query.title" || ep.RequestBody != nil {
				t.Error("query parameter moved")
			}
		}
	}
}
