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
	name           string
	lang           string
	files          map[string]string
	spec           string
	expectedRoutes []string // "METHOD /path"
	expectedDrifts []string // "METHOD /path:changeType:path"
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
		springJavaSuite(),
		springKotlinSuite(),
		ginGoSuite(),
		fastAPISuite(),
		flaskSuite(),
		nestJSSuite(),
		expressSwagger2Suite(),
		djangoDRFSuite(),
		aspNetCoreSuite(),
	}

	var totalRoute, totalDrift metrics
	totalExpectedRoutes := 0
	totalExpectedDrifts := 0
	var sb strings.Builder
	sb.WriteString("\n| Suite | Routes | Route P / R / F1 | Drift Cases | Drift P / R / F1 |\n")
	sb.WriteString("|---|---:|---|---:|---|\n")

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
		totalExpectedRoutes += len(tc.expectedRoutes)
		totalExpectedDrifts += len(tc.expectedDrifts)

		sb.WriteString(fmt.Sprintf("| %s | %d | %.2f / %.2f / %.2f | %d | %.2f / %.2f / %.2f |\n",
			tc.name, len(tc.expectedRoutes), rm.precision(), rm.recall(), rm.f1(),
			len(tc.expectedDrifts), dm.precision(), dm.recall(), dm.f1()))

		if rm.f1() < 0.95 {
			t.Errorf("%s: route F1=%.2f < 0.95\n  actual=%v\n  expected=%v", tc.name, rm.f1(), actualRoutes, tc.expectedRoutes)
		}
		if dm.f1() < 0.95 {
			t.Errorf("%s: drift F1=%.2f < 0.95\n  actual=%v\n  expected=%v", tc.name, dm.f1(), actualDrifts, tc.expectedDrifts)
		}
	}

	sb.WriteString(fmt.Sprintf("| **Overall (Micro)** | **%d** | **%.2f / %.2f / %.2f** | **%d** | **%.2f / %.2f / %.2f** |\n",
		totalExpectedRoutes,
		totalRoute.precision(), totalRoute.recall(), totalRoute.f1(),
		totalExpectedDrifts,
		totalDrift.precision(), totalDrift.recall(), totalDrift.f1()))
	t.Log(sb.String())
}

// TestStaticAnalysisBoundaries documents known static-analysis limits transparently
// (dynamic loop-registered routes, reflection-assembled responses, etc.) without inflating core F1.
func TestStaticAnalysisBoundaries(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "dynamic.ts"), []byte(`
import express from 'express';
const app = express();
const resources = ['users', 'roles', 'tenants'];
for (const r of resources) {
  app.get('/dynamic/' + r, (req, res) => res.json([]));
}
app.get('/static/health', (req, res) => res.json({ ok: true }));
`), 0o644)

	p, _, err := parser.Resolve("express", dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := p.Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	foundStatic := false
	for _, ep := range c.Endpoints {
		if ep.Method == "GET" && ep.Path == "/static/health" {
			foundStatic = true
		}
	}
	if !foundStatic {
		t.Fatalf("expected static route /static/health to be discovered, got %+v", c.Endpoints)
	}
	t.Logf("Static boundary check: discovered %d/4 routes (1 static route found; 3 runtime-loop routes intentionally outside static analysis scope)", len(c.Endpoints))
}
