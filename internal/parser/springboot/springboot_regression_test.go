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