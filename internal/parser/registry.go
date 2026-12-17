package parser

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/parser/aspnet"
	"github.com/tangchengxiang666/DocSync/internal/parser/django"
	"github.com/tangchengxiang666/DocSync/internal/parser/express"
	"github.com/tangchengxiang666/DocSync/internal/parser/fastapi"
	"github.com/tangchengxiang666/DocSync/internal/parser/flask"
	"github.com/tangchengxiang666/DocSync/internal/parser/gin"
	"github.com/tangchengxiang666/DocSync/internal/parser/nestjs"
	"github.com/tangchengxiang666/DocSync/internal/parser/springboot"
)

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "__pycache__": true,
	"dist": true, "target": true, "build": true, ".venv": true, "venv": true,
	"site-packages": true,
}

// Resolve returns a parser for lang (auto-detect when empty/auto).
func Resolve(lang, srcDir string) (CodeParser, string, error) {
	norm := normalizeLang(lang)
	if norm == "" || norm == "auto" {
		detected, err := Detect(srcDir)
		if err != nil {
			return nil, "", err
		}
		norm = detected
	}
	switch norm {
	case "spring-boot", "springboot", "java", "kotlin", "kt":
		return springboot.New(), "spring-boot", nil
	case "gin", "go":
		return gin.New(), "gin", nil
	case "fastapi", "python", "py":
		return fastapi.New(), "fastapi", nil
	case "flask":
		return flask.New(), "flask", nil
	case "django", "drf":
		return django.New(), "django", nil
	case "aspnet", "csharp", "cs", "asp.net":
		return aspnet.New(), "aspnet", nil
	case "nestjs", "nest", "ts", "typescript":
		return nestjs.New(), "nestjs", nil
	case "express", "js", "javascript":
		return express.New(), "express", nil
	default:
		return nil, "", fmt.Errorf("unknown parser %q (supported: auto, spring-boot, gin, fastapi, flask, django, aspnet, nestjs, express)", lang)
	}
}

func normalizeLang(lang string) string {
	return strings.ToLower(strings.TrimSpace(lang))
}

type detectScore struct {
	spring  int
	gin     int
	fast    int
	flask   int
	django  int
	aspnet  int
	nest    int
	express int
	java    int
	goCnt   int
	py      int
	cs      int
	ts      int
	js      int
}

// Detect identifies the dominant framework under srcDir.
func Detect(srcDir string) (string, error) {
	info, err := os.Stat(srcDir)
	if err != nil {
		return "", fmt.Errorf("detect: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("detect: %q is not a directory", srcDir)
	}
	var s detectScore
	hasSrc := false
	_ = filepath.Walk(srcDir, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if fi.IsDir() {
			if skipDirs[fi.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		switch ext {
		case ".java", ".kt":
			s.java++
			hasSrc = true
			if fileContains(path, "org.springframework") || fileContains(path, "@RestController") {
				s.spring++
			}
		case ".go":
			s.goCnt++
			hasSrc = true
			if fileContains(path, "github.com/gin-gonic/gin") || fileContains(path, "gin.Engine") {
				s.gin++
			}
		case ".py":
			s.py++
			hasSrc = true
			if fileContains(path, "fastapi") || fileContains(path, "APIRouter") {
				s.fast++
			}
			if fileContains(path, "from flask") || fileContains(path, "import flask") || fileContains(path, "Flask(") {
				s.flask++
			}
			if fileContains(path, "rest_framework") || fileContains(path, "APIView") || fileContains(path, "DefaultRouter") {
				s.django++
			}
		case ".cs":
			s.cs++
			hasSrc = true
			if fileContains(path, "[ApiController]") || fileContains(path, "Microsoft.AspNetCore.Mvc") || fileContains(path, "[HttpGet") {
				s.aspnet++
			}
		case ".ts":
			if strings.HasSuffix(path, ".d.ts") || strings.HasSuffix(path, ".spec.ts") || strings.HasSuffix(path, ".test.ts") {
				return nil
			}
			s.ts++
			hasSrc = true
			if fileContains(path, "@nestjs/common") || fileContains(path, "@Controller") {
				s.nest++
			}
			if fileContains(path, "from 'express'") || fileContains(path, `from "express"`) || fileContains(path, "require('express')") || fileContains(path, `require("express")`) {
				s.express++
			}
		case ".js", ".mjs", ".cjs":
			if strings.HasSuffix(path, ".spec.js") || strings.HasSuffix(path, ".test.js") {
				return nil
			}
			s.js++
			hasSrc = true
			if fileContains(path, "require('express')") || fileContains(path, `require("express")`) || fileContains(path, "from 'express'") || fileContains(path, `from "express"`) {
				s.express++
			}
		}
		return nil
	})
	if !hasSrc {
		return "", fmt.Errorf("no supported source files under %s", srcDir)
	}
	if winner, ok := pickFramework(s.spring, s.gin, s.fast, s.flask, s.django, s.aspnet, s.nest, s.express); ok {
		return winner, nil
	}
	return pickByCounts(s.java, s.goCnt, s.py, s.cs, s.ts, s.js)
}

func pickFramework(spring, ginScore, fast, flaskScore, djangoScore, aspnetScore, nest, expressScore int) (string, bool) {
	type cand struct {
		name  string
		score int
		order int
	}
	list := []cand{
		{"spring-boot", spring, 0},
		{"gin", ginScore, 1},
		{"fastapi", fast, 2},
		{"flask", flaskScore, 3},
		{"django", djangoScore, 4},
		{"aspnet", aspnetScore, 5},
		{"nestjs", nest, 6},
		{"express", expressScore, 7},
	}
	best := -1
	var name string
	var order int
	for _, c := range list {
		if c.score > best || (c.score == best && c.score > 0 && c.order < order) {
			best = c.score
			name = c.name
			order = c.order
		}
	}
	if best <= 0 {
		return "", false
	}
	return name, true
}

func pickByCounts(java, goCnt, py, cs, ts, js int) (string, error) {
	type cand struct {
		name  string
		count int
		order int
	}
	list := []cand{
		{"spring-boot", java, 0},
		{"gin", goCnt, 1},
		{"fastapi", py, 2},
		{"aspnet", cs, 3},
		{"nestjs", ts, 4},
		{"express", js, 5},
	}
	best := -1
	var name string
	var order int
	for _, c := range list {
		if c.count > best || (c.count == best && c.count > 0 && c.order < order) {
			best = c.count
			name = c.name
			order = c.order
		}
	}
	if best <= 0 {
		return "", fmt.Errorf("could not detect framework")
	}
	return name, nil
}

func fileContains(path, needle string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return strings.Contains(string(b), needle)
}