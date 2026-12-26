package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func sampleModel(t *testing.T) Model {
	t.Helper()
	code := &ir.Contract{
		Endpoints: []ir.Endpoint{
			{Method: "POST", Path: "/api/users"},
			{Method: "POST", Path: "/api/export"},
		},
	}
	rep := &diff.Report{
		CheckedEndpoints: 3,
		DriftedEndpoints: 3,
		BreakingCount:    1,
		WarningCount:     1,
		ZombieCount:      1,
		Endpoints: []diff.EndpointDrift{
			{
				Method: "POST", Path: "/api/users", Severity: diff.SeverityBreaking,
				Items: []diff.DriftItem{{Severity: diff.SeverityBreaking, ChangeType: diff.ChangeTypeTypeChanged, Path: "requestBody.age", OldType: "integer", NewType: "string"}},
			},
			{
				Method: "POST", Path: "/api/export", Severity: diff.SeverityWarning,
				Items: []diff.DriftItem{{Severity: diff.SeverityWarning, ChangeType: diff.ChangeTypeMissingInDoc, Path: "endpoint", Message: "endpoint exists in code, missing in OpenAPI spec"}},
			},
			{
				Method: "DELETE", Path: "/api/legacy", Severity: diff.SeverityZombie,
				Items: []diff.DriftItem{{Severity: diff.SeverityZombie, ChangeType: diff.ChangeTypeMissingInCode, Path: "endpoint", Message: "endpoint exists in doc, not found in code"}},
			},
		},
	}
	return NewModel(Options{
		Version:    "v0.4.0",
		Code:       code,
		Report:     rep,
		Lang:       i18n.LangEN,
		ExportPath: filepath.Join(t.TempDir(), "patch.json"),
	})
}

func TestTUIRefusesPatchOverSourceDocument(t *testing.T) {
	for _, source := range []string{"spec", "postman"} {
		t.Run(source, func(t *testing.T) {
			m := sampleModel(t)
			if source == "spec" {
				m.opts.SpecPath = m.opts.ExportPath
			} else {
				m.opts.PostmanCollection = m.opts.ExportPath
			}
			if err := os.WriteFile(m.opts.ExportPath, []byte("original"), 0o600); err != nil {
				t.Fatal(err)
			}
			for _, key := range "aw" {
				next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
				m = next.(Model)
			}
			if !m.statusIsError || !strings.Contains(m.statusMsg, "source document") {
				t.Fatalf("missing conflict warning: %s", m.statusMsg)
			}
			if b, err := os.ReadFile(m.opts.ExportPath); err != nil || string(b) != "original" {
				t.Fatalf("source changed: %q %v", b, err)
			}
		})
	}
}

func TestTUINavigationFilterSelectAndExport(t *testing.T) {
	m := sampleModel(t)

	// Filter to breaking only ('1')
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'1'}})
	m = next.(Model)
	if len(m.visibleEndpoints()) != 1 {
		t.Fatalf("expected 1 breaking endpoint, got %d", len(m.visibleEndpoints()))
	}

	// Back to all ('0') and toggle select all ('a')
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'0'}})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = next.(Model)
	if len(m.selectedKeys()) != 2 {
		t.Fatalf("expected 2 non-zombie endpoints selected, got %d", len(m.selectedKeys()))
	}

	// Toggle patch preview ('p')
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	m = next.(Model)
	view := m.View()
	if !strings.Contains(view, "/api/users") {
		t.Fatalf("expected patch preview to contain /api/users, got:\n%s", view)
	}

	// Export patch ('w')
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	m = next.(Model)
	if _, err := os.Stat(m.opts.ExportPath); err != nil {
		t.Fatalf("expected exported patch file: %v", err)
	}

	// Hot-switch language ('l') to Chinese
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	m = next.(Model)
	if m.lang != i18n.LangZH || !strings.Contains(m.View(), "DocSync 交互式终端") {
		t.Fatalf("expected zh TUI view after pressing 'l'")
	}
}

func TestTUIEditApifoxModuleFolderAndSyncProgress(t *testing.T) {
	m := sampleModel(t)
	m.opts.ApifoxProject = "5875719"

	// Select all ('a'), press 's' to enter confirm, press 'm' to edit module & folder
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	m = next.(Model)
	if !m.confirmSync {
		t.Fatal("expected confirmSync modal")
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = next.(Model)
	if m.editTargetStep != 1 {
		t.Fatalf("expected editTargetStep=1, got %d", m.editTargetStep)
	}
	// Type module ID "101" + Enter
	for _, r := range "101" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.editTargetStep != 2 {
		t.Fatalf("expected editTargetStep=2, got %d", m.editTargetStep)
	}
	// Type folder ID "202" + Enter -> returns to confirmSync with updated module/folder
	for _, r := range "202" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.opts.ApifoxModuleID != 101 || m.opts.ApifoxTargetFolder != 202 || !m.confirmSync {
		t.Fatalf("expected module=101 folder=202 confirmSync=true, got mod=%d dir=%d confirm=%v",
			m.opts.ApifoxModuleID, m.opts.ApifoxTargetFolder, m.confirmSync)
	}

	// Confirm sync ('y') -> enters syncing progress bar state
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	if !m.syncing {
		t.Fatal("expected syncing=true after pressing 'y'")
	}
	if !strings.Contains(m.View(), "Syncing 2 endpoints") {
		t.Fatalf("expected sync progress bar in view, got:\n%s", m.View())
	}

	// Finish sync
	next, _ = m.Update(syncResultMsg{count: 2})
	m = next.(Model)
	if m.syncing || !strings.Contains(m.statusMsg, "2") {
		t.Fatalf("expected completed sync status, got syncing=%v msg=%q", m.syncing, m.statusMsg)
	}
}

func TestTUINonApifoxEditTargetLiveInputAndEsc(t *testing.T) {
	m := sampleModel(t)
	m.opts.SyncPlatform = "postman"
	m.opts.PostmanCollection = filepath.Join(t.TempDir(), "demo.postman_collection.json")
	if err := os.WriteFile(m.opts.PostmanCollection, []byte(`{"info":{"name":"d"},"item":[]}`), 0644); err != nil {
		t.Fatal(err)
	}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'s'}})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	m = next.(Model)
	if m.editTargetStep != 3 || !m.resumeConfirm {
		t.Fatalf("step=%d resume=%v", m.editTargetStep, m.resumeConfirm)
	}
	for _, r := range "Ord" {
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = next.(Model)
	}
	view := m.View()
	if !strings.Contains(view, "Ord") || !strings.Contains(view, "█") {
		t.Fatalf("expected live edit in view:\n%s", view)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.editTargetStep != 0 || !m.confirmSync || m.editInput != "" {
		t.Fatalf("after esc: step=%d confirm=%v input=%q", m.editTargetStep, m.confirmSync, m.editInput)
	}
}
