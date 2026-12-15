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
