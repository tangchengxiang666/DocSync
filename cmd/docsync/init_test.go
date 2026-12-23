package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/config"
)

func TestInitAutoDetectSpringBootAndSpec(t *testing.T) {
	dir := t.TempDir()
	javaDir := filepath.Join(dir, "src", "main", "java", "com", "demo")
	if err := os.MkdirAll(javaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(javaDir, "DemoController.java"), []byte("@RestController\npublic class DemoController {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "docs", "openapi.yaml"), []byte("openapi: 3.0.3\npaths: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := runInit(initOptions{workDir: dir}, &out); err != nil {
		t.Fatalf("runInit: %v", err)
	}

	cfgPath := filepath.Join(dir, ".docsyncrc.yaml")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("generated config failed config.Load: %v", err)
	}
	if cfg.Parser != "spring-boot" {
		t.Fatalf("expected parser spring-boot, got %q", cfg.Parser)
	}
	if !strings.HasSuffix(filepath.ToSlash(cfg.Src), "src/main/java") {
		t.Fatalf("expected src ending in src/main/java, got %q", cfg.Src)
	}
	if !strings.HasSuffix(filepath.ToSlash(cfg.Spec), "docs/openapi.yaml") {
		t.Fatalf("expected spec ending in docs/openapi.yaml, got %q", cfg.Spec)
	}
}

func TestInitApifoxAndNoOverwriteWithoutForce(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	err := runInit(initOptions{
		workDir:       dir,
		lang:          "gin",
		src:           "./internal",
		apifoxProject: "7319597",
	}, &out)
	if err != nil {
		t.Fatalf("first runInit failed: %v", err)
	}

	cfgPath := filepath.Join(dir, ".docsyncrc.yaml")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.Parser != "gin" || cfg.ApifoxProject != "7319597" || cfg.Spec != "" {
		t.Fatalf("unexpected config: %+v", cfg)
	}

	// Second call without --force must fail
	if err := runInit(initOptions{workDir: dir}, &out); err == nil {
		t.Fatal("expected error when .docsyncrc.yaml already exists without --force")
	}

	// With --force it should overwrite cleanly
	err = runInit(initOptions{
		workDir: dir,
		specURL: "https://api.example.com/v3/api-docs",
		force:   true,
	}, &out)
	if err != nil {
		t.Fatalf("runInit --force failed: %v", err)
	}
	cfg2, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("config.Load after force: %v", err)
	}
	if cfg2.SpecURL != "https://api.example.com/v3/api-docs" || cfg2.ApifoxProject != "" {
		t.Fatalf("unexpected overwritten config: %+v", cfg2)
	}
}

func TestInitValidationErrors(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer

	if err := runInit(initOptions{
		workDir: dir,
		spec:    "./a.yaml",
		specURL: "https://example.com/spec.yaml",
	}, &out); err == nil {
		t.Fatal("expected error for multiple doc sources")
	}

	if err := runInit(initOptions{
		workDir:           dir,
		postmanCollection: "./c.json",
		yapiURL:           "https://yapi.example.com",
	}, &out); err == nil {
		t.Fatal("expected error for postman+yapi doc sources")
	}

	if err := runInit(initOptions{
		workDir: dir,
		lang:    "ruby-rails",
	}, &out); err == nil {
		t.Fatal("expected error for unknown parser")
	}
}

func TestInitDoesNotCreateOpenAPIWhenNoSpecExists(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := runInit(initOptions{workDir: dir, uiLang: "zh"}, &out); err != nil {
		t.Fatalf("runInit: %v", err)
	}
	if !strings.Contains(out.String(), "已生成配置文件") {
		t.Fatalf("expected Chinese output, got: %s", out.String())
	}

	if _, err := os.Stat(filepath.Join(dir, "openapi.yaml")); !os.IsNotExist(err) {
		t.Fatalf("expected openapi.yaml NOT to be auto-created, err=%v", err)
	}
	cfg, err := config.Load(filepath.Join(dir, ".docsyncrc.yaml"))
	if err != nil {
		t.Fatalf("generated config failed config.Load: %v", err)
	}
	if cfg.Parser != "auto" {
		t.Fatalf("expected parser auto, got %q", cfg.Parser)
	}
}

func TestInitYApiAndPostmanTemplate(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := runInit(initOptions{
		workDir:           dir,
		lang:              "gin",
		src:               "./internal",
		yapiURL:           "https://yapi.corp.example",
	}, &out); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ".docsyncrc.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	if !strings.Contains(s, "yapi_url:") || !strings.Contains(s, "yapi.corp.example") {
		t.Fatalf("missing yapi_url: %s", s)
	}

	dir2 := t.TempDir()
	if err := runInit(initOptions{
		workDir:           dir2,
		postmanCollection: "./api.postman_collection.json",
		force:             true,
	}, &out); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(dir2, ".docsyncrc.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(filepath.ToSlash(cfg.PostmanCollection), "api.postman_collection.json") {
		t.Fatalf("postman_collection=%q", cfg.PostmanCollection)
	}
}
