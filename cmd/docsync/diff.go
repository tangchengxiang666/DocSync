package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/changelog"
	"github.com/tangchengxiang666/DocSync/internal/config"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/gitdiff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/reporter"
	"github.com/tangchengxiang666/DocSync/internal/runner"
)

func newDiff() *cobra.Command {
	var (
		baseDir, headDir  string
		baseRef, headRef  string
		format, failOn    string
		output            string
		noColor           bool
		lang, configPath  string
		ignoreFile        string
		checkDescriptions bool
		threeDot          bool
	)
	var sf sourceFlags
	cmd := &cobra.Command{
		Use:          "diff [base..head | base...head | base]",
		Short:        "Compare API contracts between two source revisions or directories",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			co, format, failOn, err := mergeDiffOptions(cmd, &sf, configPath, lang, format, failOn, ignoreFile)
			if err != nil {
				return err
			}
			if len(args) > 0 {
				arg := strings.TrimSpace(args[0])
				if strings.Contains(arg, "...") {
					threeDot = true
					b, h, err := gitdiff.ParseRevArg(arg)
					if err != nil {
						return err
					}
					baseRef, headRef = b, h
				} else if strings.Contains(arg, "..") {
					b, h, err := gitdiff.ParseRevArg(arg)
					if err != nil {
						return err
					}
					baseRef, headRef = b, h
				} else {
					b, h, err := gitdiff.ParseRevArg(arg)
					if err != nil {
						return err
					}
					baseRef, headRef = b, h
				}
			}
			exitCode, err := runDiff(diffRunOpts{
				sf: sf, co: co, format: format, failOn: failOn, noColor: noColor, output: output,
				baseDir: baseDir, headDir: headDir, baseRef: baseRef, headRef: headRef,
				checkDescriptions: checkDescriptions || sf.checkDescriptions, threeDot: threeDot,
			}, os.Stdout)
			if err != nil {
				return err
			}
			if exitCode != 0 {
				os.Exit(exitCode)
			}
			return nil
		},
	}
	sf.bindPartial(cmd)
	cmd.Flags().StringVar(&baseRef, "base", "", "baseline git ref")
	cmd.Flags().StringVar(&headRef, "head", "", "target git ref (default WORKTREE when --base is set)")
	cmd.Flags().StringVar(&baseDir, "base-dir", "", "baseline source directory")
	cmd.Flags().StringVar(&headDir, "head-dir", "", "target source directory")
	cmd.Flags().StringVar(&format, "format", "text", "output format: text, markdown, json, changelog")
	cmd.Flags().StringVar(&failOn, "fail-on", "breaking", "fail threshold: breaking, warning, none")
	cmd.Flags().StringVar(&output, "output", "", "write report to file")
	cmd.Flags().BoolVar(&noColor, "no-color", false, "disable ANSI colors")
	cmd.Flags().StringVar(&lang, "lang", "", "parser language")
	cmd.Flags().StringVar(&configPath, "config", "", "path to .docsyncrc.yaml")
	cmd.Flags().StringVar(&ignoreFile, "ignore-file", "", "path to ignore rules file")
	cmd.Flags().BoolVar(&checkDescriptions, "check-descriptions", false, "detect description changes")
	return cmd
}

func (s *sourceFlags) bindPartial(cmd *cobra.Command) {
	cmd.Flags().StringVar(&s.src, "src", "", "source subdirectory within repo or default scan root")
	cmd.Flags().StringArrayVar(&s.files, "file", nil, "limit scan to specific source file(s)")
}

type diffRunOpts struct {
	sf                sourceFlags
	co                checkOpts
	format            string
	failOn            string
	noColor           bool
	output            string
	baseDir           string
	headDir           string
	baseRef           string
	headRef           string
	checkDescriptions bool
	threeDot          bool
}

func mergeDiffOptions(cmd *cobra.Command, sf *sourceFlags, configPath, lang, format, failOn, ignoreFile string) (checkOpts, string, string, error) {
	cfg, err := loadConfigFile(configPath)
	if err != nil {
		return checkOpts{}, format, failOn, err
	}
	co := checkOpts{lang: lang, rules: diff.FilterRules{}}
	uiLangFlag, _ := cmd.Flags().GetString("ui-lang")
	if cfg != nil {
		co = applyConfigToFlags(cmd, sf, cfg, false)
		if cmd.Flags().Changed("lang") {
			co.lang = lang
		}
		if cfg.Format != "" && !cmd.Flags().Changed("format") {
			format = cfg.Format
		}
		if cfg.FailOn != "" && !cmd.Flags().Changed("fail-on") {
			failOn = cfg.FailOn
		}
		if cfg.UILang != "" {
			co.uiLang = cfg.UILang
		}
		merged, err := config.MergeRules(cfg.Rules, ignoreFile)
		if err != nil {
			return checkOpts{}, format, failOn, err
		}
		co.rules = merged.ToFilterRules()
	} else if ignoreFile != "" {
		r, err := config.LoadIgnoreFile(ignoreFile)
		if err != nil {
			return checkOpts{}, format, failOn, err
		}
		co.rules = r.ToFilterRules()
	}
	if cmd.Flags().Changed("ui-lang") || uiLangFlag != "" {
		co.uiLang = uiLangFlag
	}
	return co, format, failOn, nil
}

func runDiff(opts diffRunOpts, stdout io.Writer) (int, error) {
	switch opts.format {
	case "text", "markdown", "json", "changelog":
	default:
		return 2, fmt.Errorf("unknown format %q", opts.format)
	}
	switch opts.failOn {
	case "breaking", "warning", "none":
	default:
		return 2, fmt.Errorf("unknown fail-on %q", opts.failOn)
	}
	if err := validateDiffSources(opts); err != nil {
		return 2, err
	}

	uiLang, err := i18n.Resolve(opts.co.uiLang)
	if err != nil {
		return 2, err
	}
	lang := opts.co.lang
	if lang == "" {
		lang = "auto"
	}

	cmpOpts := diff.CompareOptions{CheckDescriptions: opts.checkDescriptions}
	var report *diff.Report

	useDirs := opts.baseDir != "" || opts.headDir != ""
	if useDirs {
		base := opts.baseDir
		head := opts.headDir
		if base == "" {
			return 2, fmt.Errorf("--base-dir is required when using directory mode")
		}
		if head == "" {
			if opts.sf.src != "" {
				head = opts.sf.src
			} else {
				head = "."
			}
		}
		report, err = runner.DiffDirectories(base, head, lang, opts.sf.files, cmpOpts, opts.co.rules)
		if err != nil {
			return 2, err
		}
	} else {
		rep, err := diffFromGitRefs(opts, lang, cmpOpts)
		if err != nil {
			return 2, err
		}
		report = rep
	}

	if err := writeDiffReport(stdout, opts, report, uiLang); err != nil {
		return 2, err
	}
	if shouldFailSource(report, opts.failOn) {
		return 1, nil
	}
	return 0, nil
}

func validateDiffSources(opts diffRunOpts) error {
	dirMode := opts.baseDir != "" || opts.headDir != ""
	refMode := opts.baseRef != "" || opts.headRef != ""
	if dirMode && refMode {
		return fmt.Errorf("--base-dir/--head-dir cannot be combined with --base/--head or positional git refs")
	}
	if !dirMode && !refMode && len(opts.sf.files) == 0 {
		return fmt.Errorf("specify git refs (positional or --base/--head) or --base-dir/--head-dir")
	}
	return nil
}

func diffFromGitRefs(opts diffRunOpts, lang string, cmpOpts diff.CompareOptions) (*diff.Report, error) {
	return runner.DiffRevisions(runner.RevisionOptions{
		Src: opts.sf.src, Lang: lang, Files: opts.sf.files,
		Base: opts.baseRef, Head: opts.headRef, ThreeDot: opts.threeDot,
	}, cmpOpts, opts.co.rules)
}

func writeDiffReport(w io.Writer, opts diffRunOpts, report *diff.Report, uiLang i18n.Lang) error {
	out := w
	var f *os.File
	if opts.output != "" {
		var err error
		f, err = os.Create(opts.output)
		if err != nil {
			return err
		}
		defer f.Close()
		out = f
	}
	switch opts.format {
	case "text":
		reporter.WriteTextLocalized(out, report, opts.noColor, uiLang)
	case "markdown":
		reporter.WriteMarkdownLocalized(out, report, uiLang)
	case "json":
		if err := reporter.WriteJSON(out, report); err != nil {
			return err
		}
	case "changelog":
		chOpts := changelog.Options{Format: "markdown", UILang: string(uiLang)}
		b, err := changelog.Generate(report, chOpts)
		if err != nil {
			return err
		}
		_, err = out.Write(b)
		return err
	}
	return nil
}

func shouldFailSource(report *diff.Report, failOn string) bool {
	switch failOn {
	case "none":
		return false
	case "warning":
		return report.BreakingCount > 0 || report.WarningCount > 0
	default:
		return report.BreakingCount > 0
	}
}
