package springboot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseChangedDTOOnly(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "src", "main", "java", "com", "demo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	dtoPath := filepath.Join(root, "FooDTO.java")
	ctrlPath := filepath.Join(root, "FooController.java")
	otherPath := filepath.Join(root, "BarController.java")
	if err := os.WriteFile(dtoPath, []byte(`package com.demo;
public class FooDTO { private String name; public String getName(){return name;} }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ctrlPath, []byte(`package com.demo;
import org.springframework.web.bind.annotation.*;
@RestController
@RequestMapping("/foo")
public class FooController {
  @PostMapping("/save")
  public FooDTO save(@RequestBody FooDTO dto) { return dto; }
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otherPath, []byte(`package com.demo;
import org.springframework.web.bind.annotation.*;
@RestController
@RequestMapping("/bar")
public class BarController {
  @GetMapping("/ping")
  public String ping() { return "ok"; }
}`), 0o644); err != nil {
		t.Fatal(err)
	}

	srcDir := filepath.Join(dir, "src", "main", "java")
	c, err := New().ParseChanged(srcDir, []string{dtoPath})
	if err != nil {
		t.Fatal(err)
	}
	foundFoo := false
	for _, ep := range c.Endpoints {
		if strings.Contains(ep.Path, "/foo") {
			foundFoo = true
		}
		if strings.Contains(ep.Path, "/bar") {
			t.Fatalf("unexpected bar endpoint %s", ep.Path)
		}
	}
	if !foundFoo {
		t.Fatalf("endpoints=%+v", c.Endpoints)
	}
}

func TestParseChangedNestedGenericVO(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "src", "main", "java", "com", "demo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"ReportPageVO.java": `package com.demo; public class ReportPageVO { private String title; }`,
		"PageVO.java": `package com.demo; public class PageVO<T> { private T data; }`,
		"Result.java":   `package com.demo; public class Result<T> { private T data; public T getData(){return data;} }`,
		"ReportController.java": `package com.demo;
import org.springframework.web.bind.annotation.*;
@RestController
@RequestMapping("/r")
public class ReportController {
  @PostMapping("/page")
  public Result<PageVO<ReportPageVO>> page() { return null; }
}`,
		"OtherController.java": `package com.demo;
import org.springframework.web.bind.annotation.*;
@RestController
@RequestMapping("/other")
public class OtherController {
  @GetMapping("/x") public String x() { return "x"; }
}`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	voPath := filepath.Join(root, "ReportPageVO.java")
	srcDir := filepath.Join(dir, "src", "main", "java")
	c, err := New().ParseChanged(srcDir, []string{voPath})
	if err != nil {
		t.Fatal(err)
	}
	var hasR, hasOther bool
	for _, ep := range c.Endpoints {
		if strings.HasPrefix(ep.Path, "/r") {
			hasR = true
		}
		if strings.HasPrefix(ep.Path, "/other") {
			hasOther = true
		}
	}
	if !hasR || hasOther {
		t.Fatalf("endpoints=%+v", c.Endpoints)
	}
}

func TestParseChangedListGenericAndCycle(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "src", "main", "java", "com", "demo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"ChildDTO.java": `package com.demo; public class ChildDTO { private String id; }`,
		"WrapDTO.java": `package com.demo;
import java.util.List;
public class WrapDTO { private List<ChildDTO> items; }`,
		"NodeA.java": `package com.demo; public class NodeA { private NodeB next; }`,
		"NodeB.java": `package com.demo; public class NodeB { private NodeA back; }`,
		"ApiController.java": `package com.demo;
import org.springframework.web.bind.annotation.*;
@RestController
@RequestMapping("/api")
public class ApiController {
  @PostMapping("/wrap") public WrapDTO wrap(@RequestBody WrapDTO w) { return w; }
  @PostMapping("/node") public NodeA node(@RequestBody NodeA n) { return n; }
}`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	childPath := filepath.Join(root, "ChildDTO.java")
	srcDir := filepath.Join(dir, "src", "main", "java")
	c, err := New().ParseChanged(srcDir, []string{childPath})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) == 0 {
		t.Fatal("expected wrap endpoint")
	}
}

func TestParseChangedRelativeSrcPath(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "src", "main", "java", "com", "demo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	dto := filepath.Join(root, "Dto.java")
	if err := os.WriteFile(dto, []byte(`package com.demo; public class Dto { private String x; }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "C.java"), []byte(`package com.demo;
import org.springframework.web.bind.annotation.*;
@RestController
public class C {
  @PostMapping("/d") public Dto d(@RequestBody Dto x) { return x; }
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	relSrc, _ := filepath.Rel(wd, filepath.Join(dir, "src", "main", "java"))
	relDto, _ := filepath.Rel(wd, dto)
	c, err := New().ParseChanged(relSrc, []string{relDto})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("%+v", c.Endpoints)
	}
}