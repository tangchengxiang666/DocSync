package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
	"github.com/tangchengxiang666/DocSync/internal/config"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/mcp"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/progress"
	"github.com/tangchengxiang666/DocSync/internal/reporter"
	"github.com/tangchengxiang666/DocSync/internal/runner"
	"github.com/spf13/cobra"
)

var version = "dev"

func resolvedVersion() string {
	if version != "" && version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		v := strings.TrimSpace(bi.Main.Version)
		if v != "" && v != "(devel)" {
			return v
		}
	}
	return version
}

func main() {
	if err := newRoot().Execute(); err != nil {
		os.Exit(2)
	}
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:     "docsync",
		Short:   "API documentation vs code consistency checker",
		Version: resolvedVersion(),
	}
	root.PersistentFlags().String("ui-lang", "", "output language: auto, zh, en (default: detect system language)")
	root.AddCommand(newCheck(), newPatch(), newChangelog(), newDiff(), newExport(), newMCP(), newInit(), newUI())
	return root
}

type sourceFlags struct {
	src           string
	spec          string
	specURL       string
	specHeaders   []string
	apifoxProject string
	apifoxModule  int
	apifoxToken   string
	apifoxBaseURL string
	gitDiff       string
	gitStaged     bool
	files         []string
	noCache           bool
	cacheTTL          int
	checkDescriptions bool
	allowEmptyFiles   bool
}

func (s *sourceFlags) bind(cmd *cobra.Command) {
	cmd.Flags().StringVar(&s.src, "src", "", "source directory")
	cmd.Flags().StringVar(&s.spec, "spec", "", "OpenAPI 3.0 spec file")
	cmd.Flags().StringVar(&s.specURL, "spec-url", "", "OpenAPI 3.0 spec URL")
	cmd.Flags().StringArrayVar(&s.specHeaders, "spec-header", nil, "HTTP header for spec-url (Key:Value), repeatable")
	cmd.Flags().StringVar(&s.apifoxProject, "apifox-project", "", "Apifox project id")
	cmd.Flags().IntVar(&s.apifoxModule, "apifox-module", 0, "Apifox target module id (for multi-module projects)")
	cmd.Flags().StringVar(&s.apifoxToken, "apifox-token", "", "Apifox access token")
	cmd.Flags().StringVar(&s.apifoxBaseURL, "apifox-base-url", "", "Apifox API base URL")
	cmd.Flags().StringVar(&s.gitDiff, "git-diff", "", "git base ref for incremental scan")
	cmd.Flags().BoolVar(&s.gitStaged, "git-staged", false, "only scan staged git changes")
	cmd.Flags().StringArrayVar(&s.files, "file", nil, "limit scan to specific source file(s), repeatable")
	cmd.Flags().BoolVar(&s.noCache, "no-cache", false, "disable local Apifox export cache")
	cmd.Flags().IntVar(&s.cacheTTL, "cache-ttl", int(apifox.DefaultCacheTTL/time.Second), "local Apifox export cache TTL in seconds (0 to disable)")
	cmd.Flags().BoolVar(&s.checkDescriptions, "check-descriptions", false, "detect @Schema(description) and comment description changes")
}

func (s *sourceFlags) resolvedCacheTTL() time.Duration {
	if s.noCache || s.cacheTTL <= 0 {
		return 0
	}
	return time.Duration(s.cacheTTL) * time.Second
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
		return runner.DocSource{}, fmt.Errorf("src is required (flag --src or .docsyncrc.yaml)")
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
				ApifoxProjectID: s.apifoxProject, ApifoxModuleID: s.apifoxModule, ApifoxToken: s.apifoxToken, ApifoxBaseURL: s.apifoxBaseURL,
			}, nil
		}
		if hasURL {
			return runner.DocSource{
				SpecURL: s.specURL, SpecHeaders: headers,
				ApifoxProjectID: s.apifoxProject, ApifoxModuleID: s.apifoxModule, ApifoxToken: s.apifoxToken, ApifoxBaseURL: s.apifoxBaseURL,
			}, nil
		}
		return runner.DocSource{
			ApifoxProjectID: s.apifoxProject, ApifoxModuleID: s.apifoxModule, ApifoxToken: s.apifoxToken, ApifoxBaseURL: s.apifoxBaseURL,
			CacheTTL: s.resolvedCacheTTL(),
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
		ApifoxProjectID: s.apifoxProject, ApifoxModuleID: s.apifoxModule, ApifoxToken: s.apifoxToken, ApifoxBaseURL: s.apifoxBaseURL,
		CacheTTL: s.resolvedCacheTTL(),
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
		ApifoxProjectID: src.ApifoxProjectID, ApifoxModuleID: src.ApifoxModuleID, ApifoxToken: src.ApifoxToken, ApifoxBaseURL: src.ApifoxBaseURL,
		CacheTTL: src.CacheTTL,
	}
}

type checkOpts struct {
	lang       string
	configPath string
	uiLang     string
	rules      diff.FilterRules
}

func newCheck() *cobra.Command {
	var sf sourceFlags
	var format, failOn string
	var noColor bool
	var lang, configPath string
	var ignoreFile string
	var allowEmptyFiles bool
	cmd := &cobra.Command{
		Use:          "check",
		Short:        "Compare source code against OpenAPI spec",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			co, format, failOn, err := mergeCheckOptions(cmd, &sf, configPath, lang, format, failOn, ignoreFile)
			if err != nil {
				return err
			}
			sf.allowEmptyFiles = allowEmptyFiles
			exitCode, err := runCheck(sf, co, format, failOn, noColor, os.Stdout)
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
	cmd.Flags().StringVar(&lang, "lang", "", "parser language (auto, spring-boot, gin, fastapi, flask, django, aspnet, nestjs, express)")
	cmd.Flags().StringVar(&configPath, "config", "", "path to .docsyncrc.yaml (default: discover upward)")
	cmd.Flags().StringVar(&ignoreFile, "ignore-file", "", "path to ignore rules file")
	cmd.Flags().BoolVar(&allowEmptyFiles, "allow-empty-files", false, "return empty report when --file matches no endpoints")
	return cmd
}

func runCheck(sf sourceFlags, co checkOpts, format, failOn string, noColor bool, out io.Writer) (int, error) {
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

	uiLang, err := i18n.Resolve(co.uiLang)
	if err != nil {
		return 2, err
	}

	bar := progress.NewStderr(2)
	defer bar.Done()

	lang := co.lang
	if lang == "" {
		lang = "auto"
	}
	bar.Step(1, i18n.T(uiLang, "progress.parse"))
	code, doc, scoped, err := runner.LoadCodeAndDoc(runner.ScanOptions{
		Src: sf.src, Lang: lang, GitDiffBase: sf.gitDiff, GitStaged: sf.gitStaged, Files: sf.files,
		AllowEmptyFiles: sf.allowEmptyFiles,
	}, compareSrc)
	if err != nil {
		return 2, err
	}
	bar.Step(2, i18n.T(uiLang, "progress.diff"))
	report := runner.CompareWithOptions(code, doc, diff.CompareOptions{
		Scoped:            scoped,
		CheckDescriptions: sf.checkDescriptions,
	}, co.rules)
	bar.Done()

	switch format {
	case "text":
		reporter.WriteTextLocalized(out, report, noColor, uiLang)
	case "markdown":
		reporter.WriteMarkdownLocalized(out, report, uiLang)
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
	var endpointsFile string
	var syncApifox bool
	var targetFolder int
	var targetFolderPath string
	var overwriteBehavior string
	var dryRun bool
	var applySpec bool
	var markZombiesDeprecated bool
	var lang, configPath string
	var ignoreFile string
	cmd := &cobra.Command{
		Use:          "patch",
		Short:        "Generate incremental OpenAPI patch for drifted endpoints",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			co, cfgTargetFolder, cfgOverwrite, err := mergePatchOptions(cmd, &sf, configPath, lang, syncApifox, ignoreFile)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("target-folder") && cfgTargetFolder > 0 {
				targetFolder = cfgTargetFolder
			}
			if !cmd.Flags().Changed("apifox-overwrite") && cfgOverwrite != "" {
				overwriteBehavior = cfgOverwrite
			}
			if endpointsFile != "" {
				fileEps, err := readLinesFile(endpointsFile)
				if err != nil {
					return fmt.Errorf("read --endpoints-file: %w", err)
				}
				endpoints = append(endpoints, fileEps...)
			}
			return runPatch(sf, co, output, format, endpoints, syncApifox, targetFolder, targetFolderPath, overwriteBehavior, dryRun, applySpec, markZombiesDeprecated, os.Stdout, os.Stderr)
		},
	}
	sf.bind(cmd)
	cmd.Flags().BoolVar(&applySpec, "apply", false, "merge patch into local --spec file in place")
	cmd.Flags().BoolVar(&markZombiesDeprecated, "mark-zombies-deprecated", false, "mark doc-only (zombie) endpoints as deprecated in the patch")
	cmd.Flags().StringVar(&lang, "lang", "", "parser language (auto, spring-boot, gin, fastapi, flask, django, aspnet, nestjs, express)")
	cmd.Flags().StringVar(&configPath, "config", "", "path to .docsyncrc.yaml (default: discover upward)")
	cmd.Flags().StringVar(&output, "output", "", "write patch to file (default stdout)")
	cmd.Flags().StringVar(&format, "format", "json", "patch format: json or yaml")
	cmd.Flags().StringArrayVar(&endpoints, "endpoints", nil, "filter endpoints (e.g. POST /api/foo)")
	cmd.Flags().StringVar(&endpointsFile, "endpoints-file", "", "file containing endpoint filters (one per line)")
	cmd.Flags().BoolVar(&syncApifox, "sync-apifox", false, "import patch into Apifox project")
	cmd.Flags().IntVar(&targetFolder, "target-folder", 0, "Apifox target folder id")
	cmd.Flags().StringVar(&targetFolderPath, "target-folder-path", "", "Apifox target folder path (sets x-apifox-folder, auto-creates folders)")
	cmd.Flags().StringVar(&overwriteBehavior, "apifox-overwrite", "", "Apifox overwrite behavior: OVERWRITE_EXISTING, AUTO_MERGE, KEEP_EXISTING, CREATE_NEW")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "preview Apifox import without writing")
	cmd.Flags().StringVar(&ignoreFile, "ignore-file", "", "path to ignore rules file")
	return cmd
}

func readLinesFile(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

func runPatch(sf sourceFlags, co checkOpts, output, format string, endpoints []string, syncApifox bool, targetFolder int, targetFolderPath, overwriteBehavior string, dryRun, applySpec, markZombiesDeprecated bool, out, errOut io.Writer) (err error) {
	if applySpec && sf.spec == "" {
		return fmt.Errorf("--apply requires a local --spec file")
	}
	docFlags, err := sf.docSourceForCompare(syncApifox)
	if err != nil {
		return err
	}
	compareSrc := compareDocSource(docFlags)
	lang := co.lang
	if lang == "" {
		lang = "auto"
	}
	code, doc, scoped, err := runner.LoadCodeAndDoc(runner.ScanOptions{
		Src: sf.src, Lang: lang, GitDiffBase: sf.gitDiff, GitStaged: sf.gitStaged, Files: sf.files,
	}, compareSrc)
	if err != nil {
		return err
	}
	po := patch.Options{Format: format, Endpoints: endpoints, TargetFolderPath: targetFolderPath, MarkZombiesDeprecated: markZombiesDeprecated}
	cmpOpts := diff.CompareOptions{Scoped: scoped, CheckDescriptions: sf.checkDescriptions}
	b, sum, err := runner.PatchWithOptions(code, doc, cmpOpts, co.rules, po)
	if err != nil {
		return err
	}

	uiLang, err := i18n.Resolve(co.uiLang)
	if err != nil {
		return err
	}

	if len(endpoints) > 0 && sum.Count == 0 {
		return fmt.Errorf("%s", i18n.T(uiLang, "patch.no_matching_endpoints", strings.Join(endpoints, ", ")))
	}

	if syncApifox {
		if sum.Count == 0 {
			fmt.Fprintln(errOut, "No drifted endpoints; skipping Apifox import.")
		} else {
			importJSON := b
			if !strings.EqualFold(format, "json") {
				importJSON, _, err = runner.PatchWithOptions(code, doc, cmpOpts, co.rules, patch.Options{
					Format: "json", Endpoints: endpoints, TargetFolderPath: targetFolderPath, MarkZombiesDeprecated: markZombiesDeprecated,
				})
				if err != nil {
					return err
				}
			}
			_, err = (&apifox.Client{
				ProjectID: sf.apifoxProject, ModuleID: sf.apifoxModule, Token: sf.apifoxToken, BaseURL: sf.apifoxBaseURL,
			}).ImportOpenAPI(context.Background(), importJSON, apifox.ImportOptions{
				ModuleID:          sf.apifoxModule,
				TargetFolderID:    targetFolder,
				OverwriteBehavior: overwriteBehavior,
				DryRun:            dryRun,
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
	if err != nil {
		return err
	}
	if applySpec && sum.Count > 0 {
		patchBytes := b
		if !strings.EqualFold(format, "json") {
			patchBytes, _, err = runner.PatchWithOptions(code, doc, cmpOpts, co.rules, patch.Options{
				Format: "json", Endpoints: endpoints, TargetFolderPath: targetFolderPath, MarkZombiesDeprecated: markZombiesDeprecated,
			})
			if err != nil {
				return err
			}
		}
		if err := patch.ApplyToSpecFile(sf.spec, patchBytes); err != nil {
			return err
		}
		fmt.Fprintf(errOut, "Merged patch into %s (%d endpoints).\n", sf.spec, sum.Count)
	}
	return nil
}

func newMCP() *cobra.Command {
	return &cobra.Command{
		Use:          "mcp",
		Short:        "Start MCP server (stdio)",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return mcp.NewServerWithVersion(resolvedVersion()).Serve(os.Stdin, os.Stdout)
		},
	}
}

func loadConfigFile(explicit string) (*config.Config, error) {
	path := explicit
	if path == "" {
		var err error
		path, err = config.Discover(".")
		if err != nil {
			return nil, err
		}
		if path == "" {
			return nil, nil
		}
	}
	return config.Load(path)
}

func applyConfigToFlags(cmd *cobra.Command, sf *sourceFlags, cfg *config.Config, patchSync bool) checkOpts {
	co := checkOpts{rules: cfg.Rules.ToFilterRules()}
	if cfg.Parser != "" {
		co.lang = cfg.Parser
	}
	if cfg.Src != "" && !cmd.Flags().Changed("src") {
		sf.src = cfg.Src
	}
	explicitDoc := cmd.Flags().Changed("spec") || cmd.Flags().Changed("spec-url") || cmd.Flags().Changed("apifox-project")
	if !explicitDoc {
		if cfg.Spec != "" {
			sf.spec = cfg.Spec
		}
		if cfg.SpecURL != "" {
			sf.specURL = cfg.SpecURL
		}
		if cfg.ApifoxProject != "" {
			sf.apifoxProject = cfg.ApifoxProject
		}
	} else if patchSync && cfg.ApifoxProject != "" && !cmd.Flags().Changed("apifox-project") {
		sf.apifoxProject = cfg.ApifoxProject
	}
	if cfg.ApifoxBaseURL != "" && !cmd.Flags().Changed("apifox-base-url") {
		sf.apifoxBaseURL = cfg.ApifoxBaseURL
	}
	if cfg.ApifoxModuleID > 0 && !cmd.Flags().Changed("apifox-module") {
		sf.apifoxModule = cfg.ApifoxModuleID
	}
	if cfg.CheckDescriptions && !cmd.Flags().Changed("check-descriptions") {
		sf.checkDescriptions = true
	}
	return co
}

func mergeCheckOptions(cmd *cobra.Command, sf *sourceFlags, configPath, lang, format, failOn, ignoreFile string) (checkOpts, string, string, error) {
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
	} else if lang != "" {
		co.lang = lang
	}
	if cfg != nil {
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

func mergePatchOptions(cmd *cobra.Command, sf *sourceFlags, configPath, lang string, syncApifox bool, ignoreFile string) (checkOpts, int, string, error) {
	cfg, err := loadConfigFile(configPath)
	if err != nil {
		return checkOpts{}, 0, "", err
	}
	co := checkOpts{lang: lang, rules: diff.FilterRules{}}
	targetFolder := 0
	overwriteBehavior := ""
	if cfg != nil {
		co = applyConfigToFlags(cmd, sf, cfg, syncApifox)
		if cmd.Flags().Changed("lang") {
			co.lang = lang
		}
		targetFolder = cfg.ApifoxTargetFolder
		overwriteBehavior = cfg.ApifoxOverwriteBehavior
		merged, err := config.MergeRules(cfg.Rules, ignoreFile)
		if err != nil {
			return checkOpts{}, 0, "", err
		}
		co.rules = merged.ToFilterRules()
	} else if lang != "" {
		co.lang = lang
	}
	if cfg == nil && ignoreFile != "" {
		r, err := config.LoadIgnoreFile(ignoreFile)
		if err != nil {
			return checkOpts{}, 0, "", err
		}
		co.rules = r.ToFilterRules()
	}
	return co, targetFolder, overwriteBehavior, nil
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