package reporter

import (
	"fmt"
	"io"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
)

func WriteText(w io.Writer, report *diff.Report, noColor bool) {
	WriteTextLocalized(w, report, noColor, i18n.LangEN)
}

func WriteTextLocalized(w io.Writer, report *diff.Report, noColor bool, lang i18n.Lang) {
	if report == nil {
		report = &diff.Report{}
	}
	c := newColors(noColor)
	var header string
	if report.Mode == "source" {
		header = i18n.T(lang, "diff.header",
			report.BaseRef, report.HeadRef,
			report.CheckedEndpoints, report.DriftedEndpoints,
			report.BreakingCount, report.WarningCount)
	} else {
		header = i18n.T(lang, "report.header",
			report.CheckedEndpoints, report.DriftedEndpoints,
			report.BreakingCount, report.WarningCount, report.ZombieCount)
	}
	fmt.Fprintf(w, "%s%s%s\n\n", c.bold, header, c.reset)

	if len(report.Endpoints) == 0 && lang == i18n.LangZH {
		fmt.Fprintf(w, "%s\n", i18n.T(lang, "report.no_drift"))
		return
	}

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
			fmt.Fprintf(w, "  %s\n", FormatItemLocalized(it, lang))
		}
		fmt.Fprintln(w)
	}
}

func formatItem(it diff.DriftItem) string {
	return FormatItemLocalized(it, i18n.LangEN)
}

// FormatItemLocalized formats a single DriftItem in the requested language.
func FormatItemLocalized(it diff.DriftItem, lang i18n.Lang) string {
	switch it.ChangeType {
	case diff.ChangeTypeRequiredChanged:
		msg := localizeRequiredMsg(it.Message, lang)
		return fmt.Sprintf("~ %s: %s", it.Path, msg)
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
			return fmt.Sprintf("~ %s: %s", it.Path, i18n.T(lang, "report.type_changed", oldBase, newBase))
		}
		return fmt.Sprintf("~ %s: %s", it.Path, i18n.T(lang, "report.type_changed", old, newT))
	case diff.ChangeTypeMissingInDoc, diff.ChangeTypeAdded:
		if it.Path == "endpoint" && strings.Contains(it.Message, "added in head") {
			return "+ " + i18n.T(lang, "diff.endpoint_added")
		}
		if strings.Contains(it.Message, "endpoint exists in code") || it.Path == "endpoint" {
			return "+ " + i18n.T(lang, "report.missing_in_doc")
		}
		if strings.Contains(it.Message, "(added in head)") {
			return fmt.Sprintf("+ %s %s", it.Path, i18n.T(lang, "diff.field_added"))
		}
		if it.Path != "" {
			return fmt.Sprintf("+ %s %s", it.Path, i18n.T(lang, "report.missing_field_doc"))
		}
		return it.Message
	case diff.ChangeTypeRemoved, diff.ChangeTypeMissingInCode:
		if it.Path == "endpoint" && strings.Contains(it.Message, "removed in head") {
			return "- " + i18n.T(lang, "diff.endpoint_removed")
		}
		if it.Path == "endpoint" {
			return "- " + i18n.T(lang, "report.missing_in_code")
		}
		if strings.Contains(it.Message, "(removed in head)") {
			return fmt.Sprintf("- %s %s", it.Path, i18n.T(lang, "diff.field_removed"))
		}
		if strings.Contains(it.Message, "removed from code") {
			return fmt.Sprintf("- %s %s", it.Path, i18n.T(lang, "report.removed_from_code"))
		}
		return fmt.Sprintf("- %s", it.Message)
	case diff.ChangeTypePathParamName:
		if lang == i18n.LangZH && it.Message != "" {
			return fmt.Sprintf("~ %s: %s (%s)", it.Path, i18n.T(lang, "report.path_param_name"), it.Message)
		}
		if it.Message != "" {
			return it.Message
		}
		return fmt.Sprintf("~ %s: %s", it.Path, it.ChangeType)
	default:
		if it.Message != "" {
			return it.Message
		}
		return fmt.Sprintf("~ %s: %s", it.Path, it.ChangeType)
	}
}

func localizeRequiredMsg(msg string, lang i18n.Lang) string {
	if lang != i18n.LangZH {
		return msg
	}
	switch {
	case strings.Contains(msg, "response field became required"):
		return "响应字段在代码中变为必填"
	case strings.Contains(msg, "response field became optional"):
		return "响应字段在代码中变为可选"
	case strings.Contains(msg, "became required"):
		return "字段/参数变为必填"
	case strings.Contains(msg, "became optional"):
		return "字段/参数变为可选"
	default:
		return msg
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
