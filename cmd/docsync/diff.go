package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/changelog"
	"github.com/tangchengxiang666/DocSync/internal/config"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/gitdiff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser"
	"github.com/tangchengxiang666/DocSync/internal/reporter"
	"github.com/tangchengxiang666/DocSync/internal/runner"
)

func newDiff() *cobra.Command {
	var (
		baseDir, headDir     string
		baseRef, headRef     string
		format, failOn       string
		output               string
		noColor              bool
		lang, configPath     string
		ignoreFile           string
		checkDescriptions    bool
		threeDot             bool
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
		base = absPath(base)
		head = absPath(head)
		pair, err := runner.LoadCodePair(base, head, lang, opts.sf.files)
		if err != nil {
			return 2, err
		}
		report = runner.DiffSources(pair, cmpOpts, opts.co.rules, base, head)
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
	startDir := opts.sf.src
	if startDir == "" {
		startDir = "."
	}
	repoRoot, err := gitdiff.RepoRoot(startDir)
	if err != nil {
		return nil, fmt.Errorf("not a git repository (use --base-dir and --head-dir to compare directories outside git): %w", err)
	}
	base := opts.baseRef
	head := opts.headRef
	if base == "" && head == "" {
		return nil, fmt.Errorf("missing git ref: use positional argument or --base")
	}
	if base == "" {
		return nil, fmt.Errorf("--base ref is required")
	}
	if head == "" {
		head = "WORKTREE"
	}
	if opts.threeDot {
		merged, err := gitdiff.ResolveThreeDotBase(repoRoot, base, head)
		if err != nil {
			return nil, fmt.Errorf("invalid git ref for three-dot diff: %w", err)
		}
		base = merged
	}
	if !gitdiff.IsWorktreeRef(head) {
		if err := gitdiff.VerifyRef(repoRoot, base); err != nil {
			return nil, fmt.Errorf("invalid --base ref %q: %w", base, err)
		}
		if err := gitdiff.VerifyRef(repoRoot, head); err != nil {
			return nil, fmt.Errorf("invalid --head ref %q: %w", head, err)
		}
	} else {
		if err := gitdiff.VerifyRef(repoRoot, base); err != nil {
			return nil, fmt.Errorf("invalid --base ref %q: %w", base, err)
		}
	}
	slashRel := gitdiff.EnsureSlashPath(relSrcInRepo(repoRoot, startDir))
	if !gitdiff.IsWorktreeRef(head) {
		bTree, _ := gitdiff.TreeSHA(repoRoot, base)
		hTree, _ := gitdiff.TreeSHA(repoRoot, head)
		if bTree != "" && bTree == hTree {
			pair, err := loadGitPair(repoRoot, startDir, slashRel, head, head, lang, opts.sf.files)
			if err != nil {
				return nil, err
			}
			rep := runner.DiffSources(pair, cmpOpts, opts.co.rules, base, head)
			rep.DriftedEndpoints = 0
			rep.Endpoints = nil
			rep.BreakingCount = 0
			rep.WarningCount = 0
			rep.ZombieCount = 0
			return rep, nil
		}
	}
	pair, err := loadGitPair(repoRoot, startDir, slashRel, base, head, lang, opts.sf.files)
	if err != nil {
		return nil, err
	}
	return runner.DiffSources(pair, cmpOpts, opts.co.rules, base, displayHead(head)), nil
}

func displayHead(head string) string {
	if gitdiff.IsWorktreeRef(head) {
		return "WORKTREE"
	}
	return head
}

func relSrcInRepo(repoRoot, src string) string {
	src = filepath.Clean(absPath(src))
	repoRoot = filepath.Clean(repoRoot)
	if src == repoRoot {
		return "."
	}
	rel, err := filepath.Rel(repoRoot, src)
	if err != nil {
		return "."
	}
	return rel
}

func loadGitPair(repoRoot, srcDir, slashRel, baseRef, headRef, lang string, files []string) (*runner.SourcePair, error) {
	baseExtracted, baseOK, baseClean, err := gitdiff.ExtractRefTree(srcDir, baseRef, slashRel)
	if err != nil {
		return nil, err
	}
	headExtracted, headOK, headClean, err := gitdiff.ExtractRefTree(srcDir, headRef, slashRel)
	if err != nil {
		baseClean()
		return nil, err
	}
	defer baseClean()
	defer headClean()

	if !baseOK && !headOK {
		return nil, fmt.Errorf("source path %q not found in either revision", slashRel)
	}

	var baseDir, headDir string
	if baseOK {
		baseDir = gitdiff.JoinExtractedSrc(baseExtracted, slashRel)
	}
	if headOK {
		headDir = gitdiff.JoinExtractedSrc(headExtracted, slashRel)
	}

	logicalSrc := srcScanRoot(repoRoot, slashRel)
	allowFiles := len(files) > 0

	var relFiles []string
	if allowFiles {
		var err error
		relFiles, err = resolveRelFilesUnderSrc(logicalSrc, files)
		if err != nil {
			return nil, err
		}
	}

	if lang == "auto" {
		detectDir := headDir
		if !headOK {
			detectDir = baseDir
		}
		if detectDir != "" {
			if detected, err := parser.Detect(detectDir); err == nil && detected != "" {
				lang = detected
			}
		}
	}

	var baseFiles, headFiles []string
	if allowFiles {
		if baseOK {
			var err error
			baseFiles, err = filterExistingSideFiles(baseDir, relFiles)
			if err != nil {
				return nil, err
			}
		}
		if headOK {
			var err error
			headFiles, err = filterExistingSideFiles(headDir, relFiles)
			if err != nil {
				return nil, err
			}
		}
		if len(baseFiles) == 0 && len(headFiles) == 0 {
			return nil, fmt.Errorf("--file %q not found in either revision", strings.Join(files, ", "))
		}
	}

	var baseContract, headContract *ir.Contract
	if baseOK && (!allowFiles || len(baseFiles) > 0) {
		var err error
		baseContract, err = parseSide(baseDir, lang, baseFiles, allowFiles)
		if err != nil {
			return nil, fmt.Errorf("parse base: %w", err)
		}
	} else {
		baseContract = &ir.Contract{}
	}
	if headOK && (!allowFiles || len(headFiles) > 0) {
		var err error
		headContract, err = parseSide(headDir, lang, headFiles, allowFiles)
		if err != nil {
			return nil, fmt.Errorf("parse head: %w", err)
		}
	} else {
		headContract = &ir.Contract{}
	}
	return &runner.SourcePair{Base: baseContract, Head: headContract}, nil
}

func srcScanRoot(repoRoot, slashRel string) string {
	if slashRel == "" || slashRel == "." {
		return filepath.Clean(repoRoot)
	}
	return filepath.Join(filepath.Clean(repoRoot), filepath.FromSlash(slashRel))
}

func parseSide(dir, lang string, files []string, allowEmptyFiles bool) (*ir.Contract, error) {
	c, _, err := runner.ParseCode(runner.ScanOptions{
		Src: dir, Lang: lang, Files: files, AllowEmptyFiles: allowEmptyFiles,
	})
	return c, err
}

func resolveRelFilesUnderSrc(logicalSrc string, files []string) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	logicalSrc = filepath.Clean(absPath(logicalSrc))
	out := make([]string, 0, len(files))
	for _, raw := range files {
		rel, err := resolveRelFileUnderSrc(logicalSrc, raw)
		if err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, nil
}

func resolveRelFileUnderSrc(logicalSrc, raw string) (string, error) {
	f := strings.TrimSpace(raw)
	if f == "" {
		return "", fmt.Errorf("empty --file path")
	}
	if filepath.IsAbs(f) {
		cleanF := filepath.Clean(f)
		if info, err := os.Stat(cleanF); err == nil && info.IsDir() {
			return "", fmt.Errorf("--file %q is a directory", f)
		}
		if rel, ok := relWithinBase(logicalSrc, cleanF); ok {
			return rel, nil
		}
		return "", fmt.Errorf("--file %q is outside source directory %q", f, logicalSrc)
	}
	if info, err := os.Stat(f); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("--file %q is a directory", f)
		}
		if rel, ok := relWithinBase(logicalSrc, filepath.Clean(absPath(f))); ok {
			return rel, nil
		}
	}
	if rel, ok := relWithinBase(logicalSrc, filepath.Clean(absPath(f))); ok {
		return rel, nil
	}
	joined := filepath.Clean(filepath.Join(logicalSrc, f))
	if info, err := os.Stat(joined); err == nil && info.IsDir() {
		return "", fmt.Errorf("--file %q is a directory", joined)
	}
	if rel, ok := relWithinBase(logicalSrc, joined); ok {
		return rel, nil
	}
	return "", fmt.Errorf("--file %q is outside source directory %q", f, logicalSrc)
}

func relWithinBase(base, target string) (string, bool) {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return "", false
	}
	if strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func filterExistingSideFiles(sideDir string, relFiles []string) ([]string, error) {
	if sideDir == "" || len(relFiles) == 0 {
		return nil, nil
	}
	sideDir = filepath.Clean(absPath(sideDir))
	var out []string
	for _, rel := range relFiles {
		candidate := filepath.Join(sideDir, rel)
		info, err := os.Stat(candidate)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if info.IsDir() {
			return nil, fmt.Errorf("--file %q is a directory", rel)
		}
		out = append(out, candidate)
	}
	return out, nil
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
		chOpts := changelog.Options{Format: "markdown"}
		if uiLang == i18n.LangEN {
			chOpts.UILang = "en"
		} else {
			chOpts.UILang = "zh"
		}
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

func absPath(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}