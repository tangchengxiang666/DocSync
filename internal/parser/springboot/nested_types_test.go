package springboot

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/patch"
)

func TestNestedTypesResolveInOwnerScope(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"Models.java": `package one;
public class Models {
  public static @Deprecated class Input { String name; List<Integer> counts; Meta meta; }
  public class Meta { boolean flag; Input back; }
}`,
		"Other.java": `package two;
class Models { static class Input { String note; } }`,
		"Api.java": `package api;
import one.Models;
import one.Models.Meta;
@RestController class Api {
  @PostMapping("/java") void save(@RequestBody Models.Input request) {}
  @PostMapping("/other") void saveOther(@RequestBody two.Models.Input request) {}
  @PostMapping("/meta") void saveMeta(@RequestBody Meta request) {}
  @PostMapping("/local") void local(@RequestBody Input request) {}
  static class Input { int local; }
}`,
		"Nested.kt": `package models
class Outer {
  data class Input(val name:String, val age:Int)
}`,
		"KApi.kt": `package api
import models.Outer
@RestController class KApi {
  @PostMapping("/kotlin") fun save(@RequestBody body: Outer.Input) = body
  @PostMapping("/inner") fun inner(@RequestBody body: Inner) = body
  data class Inner(val code: String)
}`,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, _, err := patch.Export(c, patch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi.LoadBytes(raw, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Endpoints) != 6 {
		t.Fatalf("export: %s", raw)
	}
	for _, ep := range spec.Endpoints {
		if ep.RequestBody == nil {
			t.Fatalf("%s missing body", ep.Path)
		}
		p := ep.RequestBody.Properties
		switch ep.Path {
		case "/java":
			if len(p) != 3 || p["name"].Type != "string" || p["counts"].Items.Type != "integer" || p["meta"].Properties["flag"].Type != "boolean" {
				t.Fatalf("Java nested schema: %s", raw)
			}
		case "/other":
			if len(p) != 1 || p["note"] == nil {
				t.Fatalf("wrong package: %s", raw)
			}
		case "/meta":
			if p["flag"] == nil || p["back"].Properties["name"] == nil {
				t.Fatalf("sibling reference: %s", raw)
			}
		case "/local":
			if len(p) != 1 || p["local"].Type != "integer" {
				t.Fatalf("owner resolution: %s", raw)
			}
		case "/kotlin":
			if len(p) != 2 || p["age"].Type != "integer" || p["name"].Type != "string" {
				t.Fatalf("Kotlin nested schema: %s", raw)
			}
		case "/inner":
			if p["code"] == nil {
				t.Fatalf("Kotlin forward reference: %s", raw)
			}
		default:
			t.Fatalf("unexpected route %s", ep.Path)
		}
	}
	for name, want := range map[string]int{"Models.java": 4, "Other.java": 4, "Nested.kt": 2} {
		for _, changed := range []string{name, filepath.Join(dir, name)} {
			delta, err := New().ParseChanged(dir, []string{changed})
			if err != nil || len(delta.Endpoints) != want {
				t.Fatalf("changed %s: %+v %v", changed, delta, err)
			}
		}
	}
}
