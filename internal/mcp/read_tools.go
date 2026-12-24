package mcp

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/changelog"
	"github.com/tangchengxiang666/DocSync/internal/config"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/reporter"
	"github.com/tangchengxiang666/DocSync/internal/runner"
	"gopkg.in/yaml.v3"
)

type readToolArgs struct {
	toolArgs
	Keyword           string   `json:"keyword"`
	Method            string   `json:"method"`
	Path              string   `json:"path"`
	Page              int      `json:"page"`
	PageSize          int      `json:"page_size"`
	Files             []string `json:"files"`
	Base              string   `json:"base"`
	Head              string   `json:"head"`
	ThreeDot          bool     `json:"three_dot"`
	BaseDir           string   `json:"base_dir"`
	HeadDir           string   `json:"head_dir"`
	CheckDescriptions *bool    `json:"check_descriptions"`
	IgnoreFile        string   `json:"ignore_file"`
	UILang            string   `json:"ui_lang"`
}

func callReadTool(name string, schema map[string]any, raw json.RawMessage) (*toolResult, error) {
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	args := readToolArgs{Page: 1, PageSize: defaultPageSize}
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("invalid tool arguments")
	}
	if err := validateReadArgs(schema, raw, args); err != nil {
		return nil, err
	}
	if name == "inspect_project" {
		return inspectProject(args.Src, args.Config)
	}

	// Check explicit inputs before loading defaults. A project with a configured
	// document can still compare two revisions without ever contacting that platform.
	fromSource := name == "diff_api_contracts" || args.Base != "" || args.Head != "" ||
		args.BaseDir != "" || args.HeadDir != "" || args.ThreeDot
	if fromSource {
		if err := validateSourceComparison(args); err != nil {
			return nil, err
		}
	}
	cfg, err := args.applyConfig(cmp.Or(args.HeadDir, args.Src))
	if err != nil {
		return nil, err
	}
	if !fromSource && args.Src == "" {
		return nil, fmt.Errorf("src is required (argument or config)")
	}
	switch name {
	case "export_openapi":
		return exportOpenAPI(args)
	case "list_api_endpoints", "get_api_detail":
		return queryEndpoints(name, args)
	}
	rules, err := config.MergeRules(cfg.Rules, args.IgnoreFile)
	if err != nil {
		return nil, err
	}
	if args.CheckDescriptions == nil {
		args.CheckDescriptions = &cfg.CheckDescriptions
	}
	uiLang, err := i18n.Resolve(cmp.Or(args.UILang, cfg.UILang))
	if err != nil {
		return nil, err
	}
	report, err := comparisonReport(args, rules.ToFilterRules(), fromSource)
	if err != nil {
		return nil, err
	}
	if name == "generate_api_changelog" {
		return apiChangelog(report, args.Format, uiLang)
	}
	if report.Endpoints == nil {
		report.Endpoints = []diff.EndpointDrift{}
	}
	var buf strings.Builder
	switch args.Format {
	case "markdown":
		reporter.WriteMarkdownLocalized(&buf, report, uiLang)
	case "text":
		reporter.WriteTextLocalized(&buf, report, true, uiLang)
	default:
		return jsonResult(report)
	}
	return structuredResult(buf.String(), report), nil
}

func validateReadArgs(schema map[string]any, raw json.RawMessage, args readToolArgs) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return fmt.Errorf("arguments must be an object")
	}
	if required, ok := schema["required"].([]string); ok {
		for _, key := range required {
			if _, provided := fields[key]; !provided {
				return fmt.Errorf("%s is required", key)
			}
		}
	}
	properties := schema["properties"].(map[string]any)
	for key, value := range fields {
		property, ok := properties[key].(map[string]any)
		if !ok {
			return fmt.Errorf("unsupported argument %q", key)
		}
		if string(value) == "null" {
			return fmt.Errorf("%s may not be null", key)
		}
		if property["type"] == "string" {
			var s string
			if err := json.Unmarshal(value, &s); err != nil || strings.TrimSpace(s) == "" {
				return fmt.Errorf("%s must be a non-empty string", key)
			}
			if choices, ok := property["enum"].([]string); ok && !slices.Contains(choices, s) {
				return fmt.Errorf("invalid %s (use %s)", key, strings.Join(choices, ", "))
			}
		}
	}
	for _, list := range [][]string{args.Files, args.Endpoints} {
		for _, item := range list {
			if strings.TrimSpace(item) == "" {
				return fmt.Errorf("files and endpoints must contain non-empty strings")
			}
		}
	}
	if len(args.Files) > 0 && (args.GitDiffBase != "" || args.GitStaged) {
		return fmt.Errorf("files cannot be combined with git_diff_base or git_staged")
	}
	return validateGitArgs(args.GitDiffBase, args.GitStaged)
}

func validateSourceComparison(args readToolArgs) error {
	if args.hasDocument() || args.GitDiffBase != "" || args.GitStaged {
		return fmt.Errorf("source comparisons cannot be combined with a document source, git_diff_base or git_staged")
	}
	if args.BaseDir != "" || args.HeadDir != "" {
		if args.Base != "" || args.Head != "" || args.ThreeDot {
			return fmt.Errorf("base_dir/head_dir cannot be combined with Git refs or three_dot")
		}
		if args.BaseDir == "" {
			return fmt.Errorf("base_dir is required for directory comparisons")
		}
		if args.HeadDir != "" && args.Src != "" {
			return fmt.Errorf("specify either head_dir or src as the target directory")
		}
	} else if args.Base == "" {
		return fmt.Errorf("provide a Git base ref or base_dir and head_dir")
	}
	return nil
}

func comparisonReport(args readToolArgs, rules diff.FilterRules, fromSource bool) (*diff.Report, error) {
	opts := diff.CompareOptions{CheckDescriptions: args.CheckDescriptions != nil && *args.CheckDescriptions}
	if args.BaseDir != "" {
		head := cmp.Or(args.HeadDir, args.Src)
		if head == "" {
			return nil, fmt.Errorf("head_dir or src is required for directory comparisons")
		}
		return runner.DiffDirectories(args.BaseDir, head, args.Lang, args.Files, opts, rules)
	}
	if fromSource {
		return runner.DiffRevisions(runner.RevisionOptions{
			Src: args.Src, Lang: args.Lang, Files: args.Files, Base: args.Base, Head: args.Head, ThreeDot: args.ThreeDot,
		}, opts, rules)
	}
	code, doc, scoped, err := runner.LoadCodeAndDoc(runner.ScanOptions{
		Src: args.Src, Lang: args.Lang, Files: args.Files, GitDiffBase: args.GitDiffBase, GitStaged: args.GitStaged,
	}, mcpDocSource(args.toolArgs))
	if err != nil {
		return nil, err
	}
	opts.Scoped = scoped
	return runner.CompareWithOptions(code, doc, opts, rules), nil
}

func exportOpenAPI(args readToolArgs) (*toolResult, error) {
	code, _, err := runner.ParseCode(runner.ScanOptions{Src: args.Src, Lang: args.Lang, Files: args.Files})
	if err != nil {
		return nil, err
	}
	doc, _, err := patch.ExportDocument(code, patch.Options{
		Endpoints: args.Endpoints, FieldDescriptions: args.FieldDescriptions,
	})
	if err != nil {
		return nil, err
	}
	if args.Format == "yaml" || args.Format == "yml" {
		data, err := yaml.Marshal(doc)
		if err != nil {
			return nil, err
		}
		return structuredResult(string(data), doc), nil
	}
	return jsonResult(doc)
}

func apiChangelog(report *diff.Report, format string, lang i18n.Lang) (*toolResult, error) {
	data, err := changelog.Generate(report, changelog.Options{Format: "json"})
	if err != nil {
		return nil, err
	}
	text := data
	if format != "json" {
		text, err = changelog.Generate(report, changelog.Options{Format: "markdown", UILang: string(lang)})
		if err != nil {
			return nil, err
		}
	}
	return structuredResult(string(text), json.RawMessage(data)), nil
}

func jsonResult(value any) (*toolResult, error) {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return structuredResult(string(data), value), nil
}

func structuredResult(text string, value any) *toolResult {
	return &toolResult{Content: []contentBlock{{Type: "text", Text: text}}, StructuredContent: value}
}
