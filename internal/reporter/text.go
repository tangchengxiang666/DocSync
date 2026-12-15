package reporter

import (
	"fmt"
	"io"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/diff"
)

func WriteText(w io.Writer, report *diff.Report, noColor bool) {
	if report == nil {
		report = &diff.Report{}
	}
	c := newColors(noColor)
	fmt.Fprintf(w, "%sDocSync Report — Checked %d endpoints (%d drifted, %d breaking, %d warning, %d zombie)%s\n\n",
		c.bold, report.CheckedEndpoints, report.DriftedEndpoints,
		report.BreakingCount, report.WarningCount, report.ZombieCount, c.reset)

	for _, ed := range report.Endpoints {
		sevColor := c.warning
		switch ed.Severity {
		case diff.SeverityBreaking:
			sevColor = c.breaking
		case diff.SeverityZombie:
			sevColor = c.zombie
		}
		fmt.Fprintf(w, "%s[%s]%s %s %s\n", sevColor, ed.Severity, c.reset, ed.Method, ed.Path)
		for _, it := range ed.Items {
			fmt.Fprintf(w, "  %s\n", formatItem(it))
		}
		fmt.Fprintln(w)
	}
}

func formatItem(it diff.DriftItem) string {
	switch it.ChangeType {
	case diff.ChangeTypeRequiredChanged:
		return fmt.Sprintf("~ %s: %s", it.Path, it.Message)
	case diff.ChangeTypeTypeChanged:
		old, newT := it.OldType, it.NewType
		if old == "" {
			old = "?"
		}
		if newT == "" {
			newT = "?"
		}
		oldBase, newBase := baseType(old), baseType(newT)
		if oldBase != newBase {
			return fmt.Sprintf("~ %s: type changed (%s -> %s)", it.Path, oldBase, newBase)
		}
		return fmt.Sprintf("~ %s: type changed (%s -> %s)", it.Path, old, newT)
	case diff.ChangeTypeMissingInDoc, diff.ChangeTypeAdded:
		if strings.Contains(it.Message, "endpoint exists in code") || it.Path == "endpoint" {
			return "+ endpoint exists in code, missing in OpenAPI spec"
		}
		if strings.HasPrefix(it.Message, "+") {
			return it.Message
		}
		return fmt.Sprintf("+ %s (missing in doc)", it.Path)
	case diff.ChangeTypeRemoved, diff.ChangeTypeMissingInCode:
		if it.Path == "endpoint" {
			return "- endpoint exists in doc, not found in code"
		}
		if strings.Contains(it.Message, "removed from code") {
			return fmt.Sprintf("- %s (removed from code)", it.Path)
		}
		return fmt.Sprintf("- %s", it.Message)
	default:
		if it.Message != "" {
			return it.Message
		}
		return fmt.Sprintf("~ %s: %s", it.Path, it.ChangeType)
	}
}

func baseType(label string) string {
	if i := strings.Index(label, "("); i >= 0 {
		return label[:i]
	}
	return label
}

type colors struct {
	bold, reset, breaking, warning, zombie string
}

func newColors(noColor bool) colors {
	if noColor {
		return colors{bold: "", reset: "", breaking: "", warning: "", zombie: ""}
	}
	return colors{
		bold: "\033[1m", reset: "\033[0m",
		breaking: "\033[31m", warning: "\033[33m", zombie: "\033[35m",
	}
}