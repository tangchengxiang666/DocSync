package reporter

import (
	"fmt"
	"io"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
)

func WriteMarkdown(w io.Writer, report *diff.Report) {
	WriteMarkdownLocalized(w, report, i18n.LangEN)
}

func WriteMarkdownLocalized(w io.Writer, report *diff.Report, lang i18n.Lang) {
	if report == nil {
		report = &diff.Report{}
	}
	if report.Mode == "source" {
		if lang == i18n.LangZH {
			fmt.Fprintf(w, "## %s\n\n", i18n.T(lang, "diff.md_title"))
			fmt.Fprintf(w, "%s\n\n", i18n.T(lang, "diff.md_summary",
				report.BaseRef, report.HeadRef,
				report.CheckedEndpoints, report.DriftedEndpoints,
				report.BreakingCount, report.WarningCount))
		} else {
			fmt.Fprintf(w, "## DocSync source contract diff\n\n")
			fmt.Fprintf(w, "**%s → %s** — checked **%d** endpoints, **%d** drifted (**%d** breaking, **%d** warning)\n\n",
				report.BaseRef, report.HeadRef,
				report.CheckedEndpoints, report.DriftedEndpoints,
				report.BreakingCount, report.WarningCount)
		}
	} else if lang == i18n.LangZH {
		fmt.Fprintf(w, "## DocSync 漂移报告\n\n")
		fmt.Fprintf(w, "%s\n\n", i18n.T(lang, "report.md_summary",
			report.CheckedEndpoints, report.DriftedEndpoints,
			report.BreakingCount, report.WarningCount, report.ZombieCount))
	} else {
		fmt.Fprintf(w, "## DocSync Report\n\n")
		fmt.Fprintf(w, "Checked **%d** endpoints — **%d** drifted (%d breaking, %d warning, %d zombie)\n\n",
			report.CheckedEndpoints, report.DriftedEndpoints,
			report.BreakingCount, report.WarningCount, report.ZombieCount)
	}

	if len(report.Endpoints) == 0 {
		if lang == i18n.LangZH {
			fmt.Fprintf(w, "_%s_\n", i18n.T(lang, "report.no_drift"))
		} else {
			fmt.Fprintln(w, "_No drift detected._")
		}
		return
	}

	if lang == i18n.LangZH {
		fmt.Fprintf(w, "| %s | 方法 | %s | %s |\n",
			i18n.T(lang, "report.md_col_severity"),
			i18n.T(lang, "report.md_col_endpoint"),
			i18n.T(lang, "report.md_col_detail"))
	} else {
		fmt.Fprintln(w, "| Severity | Method | Path | Details |")
	}
	fmt.Fprintln(w, "| --- | --- | --- | --- |")
	for _, ed := range report.Endpoints {
		var details []string
		for _, it := range ed.Items {
			details = append(details, escapeMD(FormatItemLocalized(it, lang)))
		}
		fmt.Fprintf(w, "| %s | %s | `%s` | %s |\n",
			ed.Severity, ed.Method, escapeMD(ed.Path), strings.Join(details, "<br>"))
	}
}

func escapeMD(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}
