package main

import (
	"fmt"
	"io"
	"os"

	"github.com/docsync/docsync/internal/adapter/openapi"
	"github.com/docsync/docsync/internal/diff"
	"github.com/docsync/docsync/internal/parser/springboot"
	"github.com/docsync/docsync/internal/reporter"
	"github.com/spf13/cobra"
)

func main() {
	if err := newRoot().Execute(); err != nil {
		os.Exit(2)
	}
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "docsync",
		Short: "API documentation vs code consistency checker",
	}
	root.AddCommand(newCheck())
	return root
}

func newCheck() *cobra.Command {
	var src, spec, format, failOn string
	var noColor bool
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Compare source code against OpenAPI spec",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			exitCode, err := runCheck(src, spec, format, failOn, noColor, os.Stdout)
			if err != nil {
				return err
			}
			if exitCode != 0 {
				os.Exit(exitCode)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&src, "src", "", "source directory (required)")
	cmd.Flags().StringVar(&spec, "spec", "", "OpenAPI 3.0 spec file (required)")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text, markdown, json")
	cmd.Flags().StringVar(&failOn, "fail-on", "breaking", "fail threshold: breaking, warning, none")
	cmd.Flags().BoolVar(&noColor, "no-color", false, "disable ANSI colors")
	return cmd
}

func runCheck(src, spec, format, failOn string, noColor bool, out io.Writer) (int, error) {
	if src == "" || spec == "" {
		return 2, fmt.Errorf("--src and --spec are required")
	}
	switch format {
	case "text", "markdown", "json":
	default:
		return 2, fmt.Errorf("unknown format %q", format)
	}
	switch failOn {
	case "breaking", "warning", "none":
	default:
		return 2, fmt.Errorf("unknown fail-on %q", failOn)
	}

	parser := springboot.New()
	codeContract, err := parser.Parse(src)
	if err != nil {
		return 2, fmt.Errorf("parse source: %w", err)
	}
	loader := openapi.NewLoader(spec)
	docContract, err := loader.Load()
	if err != nil {
		return 2, fmt.Errorf("load spec: %w", err)
	}
	report := diff.Compare(codeContract, docContract)

	switch format {
	case "text":
		reporter.WriteText(out, report, noColor)
	case "markdown":
		reporter.WriteMarkdown(out, report)
	case "json":
		if err := reporter.WriteJSON(out, report); err != nil {
			return 2, err
		}
	}

	if shouldFail(report, failOn) {
		return 1, nil
	}
	return 0, nil
}

func shouldFail(report *diff.Report, failOn string) bool {
	switch failOn {
	case "none":
		return false
	case "warning":
		return report.BreakingCount > 0 || report.WarningCount > 0 || report.ZombieCount > 0
	case "breaking":
		return report.BreakingCount > 0
	default:
		return report.BreakingCount > 0
	}
}