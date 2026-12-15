package reporter

import (
	"fmt"
	"io"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/diff"
)

func WriteMarkdown(w io.Writer, report *diff.Report) {
	if report == nil {
		report = &diff.Report{}
	}
	fmt.Fprintf(w, "## DocSync Report\n\n")
	fmt.Fprintf(w, "Checked **%d** endpoints — **%d** drifted (%d breaking, %d warning, %d zombie)\n\n",
		report.CheckedEndpoints, report.DriftedEndpoints,
		report.BreakingCount, report.WarningCount, report.ZombieCount)

	if len(report.Endpoints) == 0 {
		fmt.Fprintln(w, "_No drift detected._")
		return
	}

	fmt.Fprintln(w, "| Severity | Method | Path | Details |")
	fmt.Fprintln(w, "| --- | --- | --- | --- |")
	for _, ed := range report.Endpoints {
		var details []string
		for _, it := range ed.Items {
			details = append(details, escapeMD(formatItem(it)))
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