package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
)

func TestOutputValidationPrecedesWrites(t *testing.T) {
	dir := t.TempDir()
	src, _ := demoPaths(t)
	path := filepath.Join(dir, "openapi.yaml")
	const original = "openapi: 3.0.0\npaths: {}\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runExport(sourceFlags{src: src}, checkOpts{uiLang: "invalid"}, path, "json", nil, io.Discard, nil); err == nil {
		t.Fatal("invalid language accepted")
	}
	if err := runInit(initOptions{workDir: dir, output: "openapi.yaml", force: true}, io.Discard); err == nil {
		t.Fatal("init overwrote detected spec")
	}
	check := func(dst string) {
		t.Helper()
		err := runChangelog(sourceFlags{src: src, spec: path}, checkOpts{}, dst, "markdown", "", "", "", "", "", io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "--output") {
			t.Fatalf("expected input conflict, got %v", err)
		}
	}
	check(path)
	link := filepath.Join(dir, "alias")
	if err := os.Link(path, link); err == nil {
		check(link)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != original {
		t.Fatalf("spec changed: %q %v", b, err)
	}
	var log bytes.Buffer
	err := runExport(sourceFlags{src: src}, checkOpts{uiLang: "en"}, filepath.Join(dir, "new.json"), "json", nil, io.Discard, &log)
	if err != nil || log.Len() == 0 {
		t.Fatalf("export summary missing: %v", err)
	}
}

type closedPipe struct{}

func (closedPipe) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestReportWriteFailures(t *testing.T) {
	src, spec := demoPaths(t)
	for _, format := range []string{"text", "markdown", "json", "changelog"} {
		err := writeDiffReport(closedPipe{}, diffRunOpts{format: format}, &diff.Report{}, i18n.LangEN)
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("diff %s: %v", format, err)
		}
		if format == "changelog" {
			continue
		}
		code, err := runCheck(sourceFlags{src: src, spec: spec}, checkOpts{}, format, "none", true, closedPipe{})
		if code != 2 || !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("check %s: code=%d err=%v", format, code, err)
		}
	}
}
