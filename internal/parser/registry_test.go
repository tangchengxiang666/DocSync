package parser

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectSpringBoot(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "App.java", `package x; @RestController class C {}`)
	got, err := Detect(dir)
	if err != nil || got != "spring-boot" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestDetectGin(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "main.go", `package main; import "github.com/gin-gonic/gin"`)
	got, err := Detect(dir)
	if err != nil || got != "gin" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestDetectFastAPI(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "main.py", `from fastapi import FastAPI\napp = FastAPI()`)
	got, err := Detect(dir)
	if err != nil || got != "fastapi" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestDetectNestJS(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "app.ts", `import { Controller } from '@nestjs/common'`)
	got, err := Detect(dir)
	if err != nil || got != "nestjs" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestResolveAliases(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "main.go", `package main`)
	for _, lang := range []string{"go", "gin", "java", "springboot"} {
		if _, name, err := Resolve(lang, dir); err != nil {
			t.Fatalf("lang=%s err=%v", lang, err)
		} else if name != "gin" && lang != "java" && lang != "springboot" {
			t.Fatalf("name=%s", name)
		}
	}
}

func TestUnknownLang(t *testing.T) {
	if _, _, err := Resolve("ruby", t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}

func TestSkipNodeModules(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "node_modules", "only"), "App.java", `@RestController class C {}`)
	got, err := Detect(dir)
	if err == nil {
		t.Fatalf("expected no sources, got %q", got)
	}
}

func TestDetectMixedFrameworkScores(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Main.java", `package x; class S { void m(){} }`)
	_ = os.WriteFile(filepath.Join(dir, "routes.go"), []byte(`package main
import "github.com/gin-gonic/gin"
func setup(r *gin.Engine) { r.GET("/x", nil) }
`), 0644)
	got, err := Detect(dir)
	if err != nil || got != "gin" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}