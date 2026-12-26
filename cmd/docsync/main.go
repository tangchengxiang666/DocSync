package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/adapter"
	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
	"github.com/tangchengxiang666/DocSync/internal/adapter/postman"
	"github.com/tangchengxiang666/DocSync/internal/config"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/mcp"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/progress"
	"github.com/tangchengxiang666/DocSync/internal/reporter"
	"github.com/tangchengxiang666/DocSync/internal/runner"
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
	src                 string
	spec                string
	specURL             string
	specHeaders         []string
	apifoxProject       string
	apifoxModule        int
	apifoxToken         string
	apifoxBaseURL       string
	postmanCollection   string
	postmanAPIKey       string
	postmanBaseURL      string
	postmanWorkspace    string
	yapiURL             string
	yapiToken           string
	yapiProject         int
	yapiCat             string
	yapiMerge           string
	apipostProject      string
	apipostToken        string
	apipostURL          string
	apipostOverwrite    string
	postmanTargetFolder string
	apipostTargetFolder string
	gitDiff             string
	gitStaged           bool
	files               []string
	noCache             bool
	cacheTTL            int
	checkDescriptions   bool
	allowEmptyFiles     bool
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
	cmd.Flags().StringVar(&s.postmanCollection, "postman-collection", "", "local Postman Collection v2.1 .json path or remote collection UID")
	cmd.Flags().StringVar(&s.postmanAPIKey, "postman-api-key", "", "Postman API key (env POSTMAN_API_KEY)")
	cmd.Flags().StringVar(&s.postmanBaseURL, "postman-base-url", "", "Postman API base URL")
	cmd.Flags().StringVar(&s.postmanWorkspace, "postman-workspace", "", "optional Postman workspace ID")
	cmd.Flags().StringVar(&s.yapiURL, "yapi-url", "", "YApi server root URL")
	cmd.Flags().StringVar(&s.yapiToken, "yapi-token", "", "YApi project token (env YAPI_TOKEN)")
	cmd.Flags().IntVar(&s.yapiProject, "yapi-project", 0, "optional YApi project ID")
	cmd.Flags().StringVar(&s.yapiCat, "yapi-cat", "", "optional YApi category name or catid")
	cmd.Flags().StringVar(&s.apipostProject, "apipost-project", "", "ApiPost project ID")
	cmd.Flags().StringVar(&s.apipostToken, "apipost-token", "", "ApiPost token (env APIPOST_TOKEN)")
	cmd.Flags().StringVar(&s.apipostURL, "apipost-url", "", "ApiPost OpenAPI gateway URL")
	cmd.Flags().StringVar(&s.gitDiff, "git-diff", "", "git base ref for incremental scan")
	cmd.Flags().BoolVar(&s.gitStaged, "git-staged", false, "only scan staged git changes")
	cmd.Flags().StringArrayVar(&s.files, "file", nil, "limit scan to specific source file(s), repeatable")
	cmd.Flags().BoolVar(&s.noCache, "no-cache", false, "disable local remote-platform spec cache (Apifox/Postman/YApi/ApiPost)")
	cmd.Flags().IntVar(&s.cacheTTL, "cache-ttl", int(apifox.DefaultCacheTTL/time.Second), "local remote-platform spec cache TTL in seconds (0 to disable)")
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

func (s *sourceFlags) toDocSource(includeSyncTargets bool) runner.DocSource {
	headers, _ := s.headers()
	ds := runner.DocSource{
		SpecFile:          s.spec,
		SpecURL:           s.specURL,
		SpecHeaders:       headers,
		ApifoxProjectID:   s.apifoxProject,
		ApifoxModuleID:    s.apifoxModule,
		ApifoxToken:       s.apifoxToken,
		ApifoxBaseURL:     s.apifoxBaseURL,
		PostmanCollection: s.postmanCollection,
		PostmanAPIKey:     s.postmanAPIKey,
		PostmanBaseURL:    s.postmanBaseURL,
		PostmanWorkspace:  s.postmanWorkspace,
		YApiURL:           s.yapiURL,
		YApiToken:         s.yapiToken,
		YApiProject:       s.yapiProject,
		YApiCat:           s.yapiCat,
		ApiPostProject:    s.apipostProject,
		ApiPostToken:      s.apipostToken,
		ApiPostURL:        s.apipostURL,
		CacheTTL:          s.resolvedCacheTTL(),
	}
	if !includeSyncTargets {
		return ds
	}
	return ds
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
		ds := s.toDocSource(true)
		ds.SpecHeaders = headers
		if hasSpec || hasURL {
			return ds, nil
		}
		if err := validateSinglePrimarySource(s); err != nil {
			return runner.DocSource{}, err
		}
		return ds, nil
	}
	if err := validateSinglePrimarySource(s); err != nil {
		return runner.DocSource{}, err
	}
	return s.toDocSource(true), nil
}

func validateSinglePrimarySource(s *sourceFlags) error {
	n := 0
	if s.spec != "" {
		n++
	}
	if s.specURL != "" {
		n++
	}
	if s.apifoxProject != "" {
		n++
	}
	if s.postmanCollection != "" {
		n++
	}
	if s.yapiURL != "" {
		n++
	}
	if s.apipostProject != "" {
		n++
	}
	if n != 1 {
		return fmt.Errorf("exactly one of --spec, --spec-url, --apifox-project, --postman-collection, --yapi-url, or --apipost-project must be set")
	}
	return nil
}

func compareDocSource(src runner.DocSource) runner.DocSource {
	if src.SpecFile != "" {
		return runner.DocSource{SpecFile: src.SpecFile, SpecHeaders: src.SpecHeaders}
	}
	if src.SpecURL != "" {
		return runner.DocSource{SpecURL: src.SpecURL, SpecHeaders: src.SpecHeaders}
	}
	if src.ApifoxProjectID != "" {
		return runner.DocSource{
			ApifoxProjectID: src.ApifoxProjectID, ApifoxModuleID: src.ApifoxModuleID, ApifoxToken: src.ApifoxToken, ApifoxBaseURL: src.ApifoxBaseURL,
			CacheTTL: src.CacheTTL,
		}
	}
	if src.PostmanCollection != "" {
		return runner.DocSource{
			PostmanCollection: src.PostmanCollection, PostmanAPIKey: src.PostmanAPIKey, PostmanBaseURL: src.PostmanBaseURL, PostmanWorkspace: src.PostmanWorkspace,
			CacheTTL: src.CacheTTL,
		}
	}
	if src.YApiURL != "" {
		return runner.DocSource{
			YApiURL: src.YApiURL, YApiToken: src.YApiToken, YApiProject: src.YApiProject, YApiCat: src.YApiCat, CacheTTL: src.CacheTTL,
		}
	}
	return runner.DocSource{
		ApiPostProject: src.ApiPostProject, ApiPostToken: src.ApiPostToken, ApiPostURL: src.ApiPostURL, CacheTTL: src.CacheTTL,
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
	warnApproximateRoutes(os.Stderr, uiLang, code)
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
	var syncApifox, syncPostman, syncYapi, syncApipost, syncAuto bool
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
			co, cfgTargetFolder, cfgOverwrite, err := mergePatchOptions(cmd, &sf, configPath, lang, syncApifox || syncPostman || syncYapi || syncApipost || syncAuto, ignoreFile)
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
			return runPatch(sf, co, output, format, endpoints, patchSyncOpts{
				apifox: syncApifox, postman: syncPostman, yapi: syncYapi, apipost: syncApipost, auto: syncAuto,
			}, targetFolder, targetFolderPath, overwriteBehavior, sf.yapiMerge, sf.apipostOverwrite, dryRun, applySpec, markZombiesDeprecated, os.Stdout, os.Stderr)
		},
	}
	sf.bind(cmd)
	cmd.Flags().BoolVar(&applySpec, "apply", false, "merge patch into local --spec or local --postman-collection file in place")
	cmd.Flags().BoolVar(&markZombiesDeprecated, "mark-zombies-deprecated", false, "mark doc-only (zombie) endpoints as deprecated in the patch")
	cmd.Flags().StringVar(&lang, "lang", "", "parser language (auto, spring-boot, gin, fastapi, flask, django, aspnet, nestjs, express)")
	cmd.Flags().StringVar(&configPath, "config", "", "path to .docsyncrc.yaml (default: discover upward)")
	cmd.Flags().StringVar(&output, "output", "", "write patch to file (default stdout except with --apply)")
	cmd.Flags().StringVar(&format, "format", "json", "patch format: json or yaml")
	cmd.Flags().StringArrayVar(&endpoints, "endpoints", nil, "filter endpoints (e.g. POST /api/foo)")
	cmd.Flags().StringVar(&endpointsFile, "endpoints-file", "", "file containing endpoint filters (one per line)")
	cmd.Flags().BoolVar(&syncAuto, "sync", false, "auto sync patch to configured platform (Apifox/Postman/YApi/ApiPost)")
	cmd.Flags().BoolVar(&syncApifox, "sync-apifox", false, "import patch into Apifox project")
	cmd.Flags().BoolVar(&syncPostman, "sync-postman", false, "sync patch to Postman collection (local JSON or remote UID)")
	cmd.Flags().BoolVar(&syncYapi, "sync-yapi", false, "import patch into YApi via /api/open/import_data")
	cmd.Flags().BoolVar(&syncApipost, "sync-apipost", false, "import patch into ApiPost project")
	cmd.Flags().StringVar(&sf.yapiMerge, "yapi-merge", "", "YApi import merge mode: good, normal, merge")
	cmd.Flags().StringVar(&sf.apipostOverwrite, "apipost-overwrite", "", "ApiPost overwrite: OVERWRITE_EXISTING, AUTO_MERGE, KEEP_EXISTING")
	cmd.Flags().IntVar(&targetFolder, "target-folder", 0, "Apifox target folder id")
	cmd.Flags().StringVar(&targetFolderPath, "target-folder-path", "", "target folder path or YApi category (platform-specific)")
	cmd.Flags().StringVar(&overwriteBehavior, "apifox-overwrite", "", "Apifox overwrite behavior: OVERWRITE_EXISTING, AUTO_MERGE, KEEP_EXISTING, CREATE_NEW")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "preview patch on stdout without syncing or writing local files (ignores --output)")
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

func runPatch(sf sourceFlags, co checkOpts, output, format string, endpoints []string, sync patchSyncOpts, targetFolder int, targetFolderPath, overwriteBehavior, yapiMerge, apipostOverwrite string, dryRun, applySpec, markZombiesDeprecated bool, out, errOut io.Writer) (err error) {
	if err := sync.validate(); err != nil {
		return err
	}
	// Check before any sync or in-place merge. --output contains only the patch.
	if output != "" {
		if dst, err := os.Stat(output); err == nil {
			for _, path := range []string{sf.spec, sf.postmanCollection} {
				if src, err := os.Stat(path); err == nil && os.SameFile(src, dst) {
					return fmt.Errorf("--output must differ from the source document %q; use --apply for an in-place merge", path)
				}
			}
		}
	}
	if applySpec && sf.spec == "" && !(sf.postmanCollection != "" && postman.IsLocalCollectionPath(sf.postmanCollection, "")) {
		return fmt.Errorf("--apply requires a local --spec file or local --postman-collection .json file")
	}
	docFlags, err := sf.docSourceForCompare(sync.anyEnabled())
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
	// Reject incompatible targets before any other sync, even for an empty patch.
	if applySpec && !dryRun && sf.spec != "" && doc.Swagger2 {
		return patch.ErrSwagger2Target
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
	warnApproximateRoutes(errOut, uiLang, code)

	if len(endpoints) > 0 && sum.Count == 0 {
		return fmt.Errorf("%s", i18n.T(uiLang, "patch.no_matching_endpoints", strings.Join(endpoints, ", ")))
	}
	if len(endpoints) > 0 && sum.Count > 0 {
		matchedSet := map[string]bool{}
		for _, k := range sum.Endpoints {
			matchedSet[normalizeEndpointKey(k)] = true
		}
		var unmatched []string
		for _, ep := range endpoints {
			nk := normalizeEndpointKey(ep)
			if nk != "" && !matchedSet[nk] {
				unmatched = append(unmatched, strings.TrimSpace(ep))
			}
		}
		if len(unmatched) > 0 {
			fmt.Fprintf(errOut, "warning: --endpoints filter did not match any drifted endpoint: %s\n", strings.Join(unmatched, ", "))
		}
	}

	specMergedViaSync := false
	if sync.anyEnabled() {
		platform, err := sync.resolvePlatform(sf)
		if err != nil {
			return err
		}
		if sum.Count == 0 {
			fmt.Fprintf(errOut, "No drifted endpoints; skipping %s sync.\n", platform)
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
			if err := runPlatformSync(context.Background(), platform, sf, importJSON, targetFolder, targetFolderPath, overwriteBehavior, yapiMerge, apipostOverwrite, dryRun); err != nil {
				return err
			}
			if platform == "spec" && !dryRun {
				specMergedViaSync = true
				fmt.Fprintf(errOut, "Merged patch into %s (%d endpoints).\n", sf.spec, sum.Count)
			}
		}
	}

	if applySpec && sum.Count > 0 && !dryRun && !specMergedViaSync {
		patchBytes := b
		if !strings.EqualFold(format, "json") {
			patchBytes, _, err = runner.PatchWithOptions(code, doc, cmpOpts, co.rules, patch.Options{
				Format: "json", Endpoints: endpoints, TargetFolderPath: targetFolderPath, MarkZombiesDeprecated: markZombiesDeprecated,
			})
			if err != nil {
				return err
			}
		}
		if sf.spec != "" {
			if err := patch.ApplyToSpecFile(sf.spec, patchBytes); err != nil {
				return err
			}
			fmt.Fprintf(errOut, "Merged patch into %s (%d endpoints).\n", sf.spec, sum.Count)
		} else {
			folder := firstNonEmpty(targetFolderPath, sf.postmanTargetFolder)
			_, err := (&postman.Client{Collection: sf.postmanCollection}).Sync(context.Background(), patchBytes, adapter.SyncOptions{TargetFolderPath: folder})
			if err != nil {
				return err
			}
			fmt.Fprintf(errOut, "Merged patch into Postman collection %s (%d endpoints).\n", sf.postmanCollection, sum.Count)
		}
	}

	if applySpec && !dryRun && output == "" {
		return nil
	}
	w := out
	var f *os.File
	if output != "" && !dryRun {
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
	explicitDoc := cmd.Flags().Changed("spec") || cmd.Flags().Changed("spec-url") || cmd.Flags().Changed("apifox-project") ||
		cmd.Flags().Changed("postman-collection") || cmd.Flags().Changed("yapi-url") || cmd.Flags().Changed("apipost-project")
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
		if cfg.PostmanCollection != "" {
			sf.postmanCollection = cfg.PostmanCollection
		}
		if cfg.YApiURL != "" {
			sf.yapiURL = cfg.YApiURL
		}
		if cfg.ApiPostProject != "" {
			sf.apipostProject = cfg.ApiPostProject
		}
	} else if patchSync {
		if cfg.ApifoxProject != "" && !cmd.Flags().Changed("apifox-project") {
			sf.apifoxProject = cfg.ApifoxProject
		}
		if cfg.PostmanCollection != "" && !cmd.Flags().Changed("postman-collection") {
			sf.postmanCollection = cfg.PostmanCollection
		}
		if cfg.YApiURL != "" && !cmd.Flags().Changed("yapi-url") {
			sf.yapiURL = cfg.YApiURL
		}
		if cfg.ApiPostProject != "" && !cmd.Flags().Changed("apipost-project") {
			sf.apipostProject = cfg.ApiPostProject
		}
	}
	if cfg.PostmanBaseURL != "" && !cmd.Flags().Changed("postman-base-url") {
		sf.postmanBaseURL = cfg.PostmanBaseURL
	}
	if cfg.PostmanWorkspace != "" && !cmd.Flags().Changed("postman-workspace") {
		sf.postmanWorkspace = cfg.PostmanWorkspace
	}
	if cfg.PostmanTargetFolder != "" && sf.postmanTargetFolder == "" {
		sf.postmanTargetFolder = cfg.PostmanTargetFolder
	}
	if cfg.YApiProject > 0 && !cmd.Flags().Changed("yapi-project") {
		sf.yapiProject = cfg.YApiProject
	}
	if cfg.YApiCat != "" && !cmd.Flags().Changed("yapi-cat") {
		sf.yapiCat = cfg.YApiCat
	}
	if cfg.YApiMerge != "" && !cmd.Flags().Changed("yapi-merge") {
		sf.yapiMerge = cfg.YApiMerge
	}
	if cfg.ApiPostURL != "" && !cmd.Flags().Changed("apipost-url") {
		sf.apipostURL = cfg.ApiPostURL
	}
	if cfg.ApiPostTargetFolder != "" {
		sf.apipostTargetFolder = cfg.ApiPostTargetFolder
	}
	if cfg.ApiPostOverwriteBehavior != "" && !cmd.Flags().Changed("apipost-overwrite") {
		sf.apipostOverwrite = cfg.ApiPostOverwriteBehavior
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

func normalizeEndpointKey(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	if len(fields) == 1 {
		return fields[0]
	}
	return strings.ToUpper(fields[0]) + " " + fields[1]
}
