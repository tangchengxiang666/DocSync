package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/docsync/docsync/internal/adapter/apifox"
	"github.com/docsync/docsync/internal/diff"
	"github.com/docsync/docsync/internal/mcp"
	"github.com/docsync/docsync/internal/patch"
	"github.com/docsync/docsync/internal/reporter"
	"github.com/docsync/docsync/internal/runner"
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
	root.AddCommand(newCheck(), newPatch(), newMCP())
	return root
}

type sourceFlags struct {
	src           string
	spec          string
	specURL       string
	specHeaders   []string
	apifoxProject string
	apifoxToken   string
	apifoxBaseURL string
	gitDiff       string
	gitStaged     bool
}

func (s *sourceFlags) bind(cmd *cobra.Command) {
	cmd.Flags().StringVar(&s.src, "src", "", "source directory (required)")
	cmd.Flags().StringVar(&s.spec, "spec", "", "OpenAPI 3.0 spec file")
	cmd.Flags().StringVar(&s.specURL, "spec-url", "", "OpenAPI 3.0 spec URL")
	cmd.Flags().StringArrayVar(&s.specHeaders, "spec-header", nil, "HTTP header for spec-url (Key:Value), repeatable")
	cmd.Flags().StringVar(&s.apifoxProject, "apifox-project", "", "Apifox project id")
	cmd.Flags().StringVar(&s.apifoxToken, "apifox-token", "", "Apifox access token")
	cmd.Flags().StringVar(&s.apifoxBaseURL, "apifox-base-url", "", "Apifox API base URL")
	cmd.Flags().StringVar(&s.gitDiff, "git-diff", "", "git base ref for incremental scan")
	cmd.Flags().BoolVar(&s.gitStaged, "git-staged", false, "only scan staged git changes")
}

func (s *sourceFlags) validateGit() error {
	if s.gitDiff != "" && s.gitStaged {
		return fmt.Errorf("--git-diff and --git-staged are mutually exclusive")
	}
	return nil
}

func (s *sourceFlags) headers() (map[string]string, error) {
	return runner.ParseSpecHeaders(s.specHeaders)
}

func (s *sourceFlags) docSourceForCompare(patchSync bool) (runner.DocSource, error) {
	if s.src == "" {
		return runner.DocSource{}, fmt.Errorf("--src is required")
	}
	if err := s.validateGit(); err != nil {
		return runner.DocSource{}, err
	}
	headers, err := s.headers()
	if err != nil {
		return runner.DocSource{}, err
	}

	hasSpec := s.spec != ""
	hasURL := s.specURL != ""
	if hasSpec && hasURL {
		return runner.DocSource{}, fmt.Errorf("--spec and --spec-url are mutually exclusive")
	}

	if patchSync {
		if s.apifoxProject == "" {
			return runner.DocSource{}, fmt.Errorf("--sync-apifox requires --apifox-project")
		}
		if hasSpec {
			return runner.DocSource{
				SpecFile: s.spec, SpecHeaders: headers,
				ApifoxProjectID: s.apifoxProject, ApifoxToken: s.apifoxToken, ApifoxBaseURL: s.apifoxBaseURL,
			}, nil
		}
		if hasURL {
			return runner.DocSource{
				SpecURL: s.specURL, SpecHeaders: headers,
				ApifoxProjectID: s.apifoxProject, ApifoxToken: s.apifoxToken, ApifoxBaseURL: s.apifoxBaseURL,
			}, nil
		}
		return runner.DocSource{
			ApifoxProjectID: s.apifoxProject, ApifoxToken: s.apifoxToken, ApifoxBaseURL: s.apifoxBaseURL,
		}, nil
	}

	n := 0
	if hasSpec {
		n++
	}
	if hasURL {
		n++
	}
	if s.apifoxProject != "" {
		n++
	}
	if n != 1 {
		return runner.DocSource{}, fmt.Errorf("exactly one of --spec, --spec-url, or --apifox-project must be set")
	}
	return runner.DocSource{
		SpecFile: s.spec, SpecURL: s.specURL, SpecHeaders: headers,
		ApifoxProjectID: s.apifoxProject, ApifoxToken: s.apifoxToken, ApifoxBaseURL: s.apifoxBaseURL,
	}, nil
}

func compareDocSource(src runner.DocSource) runner.DocSource {
	if src.SpecFile != "" {
		return runner.DocSource{SpecFile: src.SpecFile, SpecHeaders: src.SpecHeaders}
	}
	if src.SpecURL != "" {
		return runner.DocSource{SpecURL: src.SpecURL, SpecHeaders: src.SpecHeaders}
	}
	return runner.DocSource{
		ApifoxProjectID: src.ApifoxProjectID, ApifoxToken: src.ApifoxToken, ApifoxBaseURL: src.ApifoxBaseURL,
	}
}

func newCheck() *cobra.Command {
	var sf sourceFlags
	var format, failOn string
	var noColor bool
	cmd := &cobra.Command{
		Use:          "check",
		Short:        "Compare source code against OpenAPI spec",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			exitCode, err := runCheck(sf, format, failOn, noColor, os.Stdout)
			if err != nil {
				return err
			}
			if exitCode != 0 {
				os.Exit(exitCode)
			}
			return nil
		},
	}
	sf.bind(cmd)
	cmd.Flags().StringVar(&format, "format", "text", "output format: text, markdown, json")
	cmd.Flags().StringVar(&failOn, "fail-on", "breaking", "fail threshold: breaking, warning, none")
	cmd.Flags().BoolVar(&noColor, "no-color", false, "disable ANSI colors")
	return cmd
}

func runCheck(sf sourceFlags, format, failOn string, noColor bool, out io.Writer) (int, error) {
	docFlags, err := sf.docSourceForCompare(false)
	if err != nil {
		return 2, err
	}
	compareSrc := compareDocSource(docFlags)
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

	code, scoped, err := runner.ParseCode(runner.ScanOptions{
		Src: sf.src, GitDiffBase: sf.gitDiff, GitStaged: sf.gitStaged,
	})
	if err != nil {
		return 2, fmt.Errorf("parse source: %w", err)
	}
	doc, err := runner.LoadDoc(compareSrc)
	if err != nil {
		return 2, fmt.Errorf("load spec: %w", err)
	}
	report := runner.Compare(code, doc, scoped)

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

func newPatch() *cobra.Command {
	var sf sourceFlags
	var output, format string
	var endpoints []string
	var syncApifox bool
	var targetFolder int
	var dryRun bool
	cmd := &cobra.Command{
		Use:          "patch",
		Short:        "Generate incremental OpenAPI patch for drifted endpoints",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPatch(sf, output, format, endpoints, syncApifox, targetFolder, dryRun, os.Stdout, os.Stderr)
		},
	}
	sf.bind(cmd)
	cmd.Flags().StringVar(&output, "output", "", "write patch to file (default stdout)")
	cmd.Flags().StringVar(&format, "format", "json", "patch format: json or yaml")
	cmd.Flags().StringArrayVar(&endpoints, "endpoints", nil, "filter endpoints (e.g. POST /api/foo)")
	cmd.Flags().BoolVar(&syncApifox, "sync-apifox", false, "import patch into Apifox project")
	cmd.Flags().IntVar(&targetFolder, "target-folder", 0, "Apifox target folder id")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "preview Apifox import without writing")
	return cmd
}

func runPatch(sf sourceFlags, output, format string, endpoints []string, syncApifox bool, targetFolder int, dryRun bool, out, errOut io.Writer) error {
	docFlags, err := sf.docSourceForCompare(syncApifox)
	if err != nil {
		return err
	}
	compareSrc := compareDocSource(docFlags)
	code, scoped, err := runner.ParseCode(runner.ScanOptions{
		Src: sf.src, GitDiffBase: sf.gitDiff, GitStaged: sf.gitStaged,
	})
	if err != nil {
		return fmt.Errorf("parse source: %w", err)
	}
	doc, err := runner.LoadDoc(compareSrc)
	if err != nil {
		return fmt.Errorf("load spec: %w", err)
	}
	b, sum, err := runner.Patch(code, doc, scoped, patch.Options{Format: format, Endpoints: endpoints})
	if err != nil {
		return err
	}

	if syncApifox {
		if sum.Count == 0 {
			fmt.Fprintln(errOut, "No drifted endpoints; skipping Apifox import.")
		} else {
			importJSON, _, err := runner.Patch(code, doc, scoped, patch.Options{Format: "json", Endpoints: endpoints})
			if err != nil {
				return err
			}
			_, err = (&apifox.Client{
				ProjectID: sf.apifoxProject, Token: sf.apifoxToken, BaseURL: sf.apifoxBaseURL,
			}).ImportOpenAPI(context.Background(), importJSON, apifox.ImportOptions{
				TargetFolderID: targetFolder,
				DryRun:         dryRun,
			})
			if err != nil {
				return err
			}
		}
	}

	w := out
	var f *os.File
	if output != "" {
		f, err = os.Create(output)
		if err != nil {
			return err
		}
		defer func() {
			if cerr := f.Close(); cerr != nil && err == nil {
				err = cerr
			}
		}()
		w = f
	}
	_, err = w.Write(b)
	return err
}

func newMCP() *cobra.Command {
	return &cobra.Command{
		Use:          "mcp",
		Short:        "Start MCP server (stdio)",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return mcp.NewServer().Serve(os.Stdin, os.Stdout)
		},
	}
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