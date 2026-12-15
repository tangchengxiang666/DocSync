package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/parser"
)

type initOptions struct {
	workDir       string
	src           string
	lang          string
	spec          string
	specURL       string
	apifoxProject string
	output        string
	force         bool
}

var candidateSrcDirs = []string{
	"src/main/java",
	"src",
	"internal",
	"app",
	".",
}

var candidateSpecFiles = []string{
	"openapi.yaml",
	"openapi.yml",
	"openapi.json",
	"docs/openapi.yaml",
	"docs/openapi.yml",
	"docs/openapi.json",
	"swagger.yaml",
	"swagger.yml",
	"swagger.json",
	"api/openapi.yaml",
	"api/openapi.json",
}

func newInit() *cobra.Command {
	var opts initOptions
	cmd := &cobra.Command{
		Use:          "init",
		Short:        "Generate a .docsyncrc.yaml config file in the current project",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runInit(opts, os.Stdout)
		},
	}
	cmd.Flags().StringVar(&opts.src, "src", "", "source directory (auto-detected if omitted)")
	cmd.Flags().StringVar(&opts.lang, "lang", "", "parser: auto, spring-boot, gin, fastapi, nestjs (auto-detected if omitted)")
	cmd.Flags().StringVar(&opts.spec, "spec", "", "local OpenAPI 3.0 file path")
	cmd.Flags().StringVar(&opts.specURL, "spec-url", "", "remote OpenAPI HTTP(S) URL")
	cmd.Flags().StringVar(&opts.apifoxProject, "apifox-project", "", "Apifox project ID")
	cmd.Flags().StringVar(&opts.output, "output", ".docsyncrc.yaml", "output config file path")
	cmd.Flags().BoolVar(&opts.force, "force", false, "overwrite existing config file")
	return cmd
}

func runInit(opts initOptions, out io.Writer) error {
	workDir := opts.workDir
	if workDir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("get working directory: %w", err)
		}
		workDir = wd
	}

	// Validate mutually exclusive doc sources (0 or 1 allowed)
	docCount := 0
	if strings.TrimSpace(opts.spec) != "" {
		docCount++
	}
	if strings.TrimSpace(opts.specURL) != "" {
		docCount++
	}
	if strings.TrimSpace(opts.apifoxProject) != "" {
		docCount++
	}
	if docCount > 1 {
		return fmt.Errorf("at most one of --spec, --spec-url, or --apifox-project may be specified")
	}

	// Validate explicit --lang if provided
	resolvedLang := ""
	if strings.TrimSpace(opts.lang) != "" {
		norm, err := normalizeInitLang(opts.lang)
		if err != nil {
			return err
		}
		resolvedLang = norm
	}

	outputPath := opts.output
	if outputPath == "" {
		outputPath = ".docsyncrc.yaml"
	}
	if !filepath.IsAbs(outputPath) {
		outputPath = filepath.Join(workDir, outputPath)
	}
	if !opts.force {
		if _, err := os.Stat(outputPath); err == nil {
			return fmt.Errorf("%s already exists (use --force to overwrite)", opts.output)
		}
	}

	// Resolve source dir & framework
	srcVal := strings.TrimSpace(opts.src)
	detectedLang := ""
	if srcVal == "" {
		srcVal, detectedLang = detectProjectSource(workDir)
	} else {
		probeDir := srcVal
		if !filepath.IsAbs(probeDir) {
			probeDir = filepath.Join(workDir, probeDir)
		}
		if d, err := parser.Detect(probeDir); err == nil {
			detectedLang = d
		}
	}
	if srcVal == "" {
		srcVal = "./src"
	}
	if resolvedLang == "" {
		if detectedLang != "" {
			resolvedLang = detectedLang
		} else {
			resolvedLang = "auto"
		}
	}

	// Resolve spec source
	specVal := strings.TrimSpace(opts.spec)
	specURLVal := strings.TrimSpace(opts.specURL)
	apifoxVal := strings.TrimSpace(opts.apifoxProject)
	if docCount == 0 {
		if found := detectSpecFile(workDir); found != "" {
			specVal = found
		}
	}

	content := renderInitConfig(resolvedLang, srcVal, specVal, specURLVal, apifoxVal)
	if dir := filepath.Dir(outputPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create directory: %w", err)
		}
	}
	if err := os.WriteFile(outputPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write config: %w", err)
	}

	displayPath := opts.output
	if displayPath == "" {
		displayPath = ".docsyncrc.yaml"
	}
	_, _ = fmt.Fprintf(out, "Created %s (parser: %s, src: %s)\n", displayPath, resolvedLang, srcVal)
	if specVal == "" && specURLVal == "" && apifoxVal == "" {
		_, _ = fmt.Fprintln(out, "Next: set spec / spec_url / apifox_project in the config file, then run: docsync check")
	} else {
		_, _ = fmt.Fprintln(out, "Next: run 'docsync check' (or 'docsync check --git-diff origin/main' for incremental PR scan)")
	}
	return nil
}

func normalizeInitLang(lang string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "auto":
		return "auto", nil
	case "spring-boot", "springboot", "java":
		return "spring-boot", nil
	case "gin", "go":
		return "gin", nil
	case "fastapi", "python", "py":
		return "fastapi", nil
	case "nestjs", "nest", "ts", "typescript":
		return "nestjs", nil
	default:
		return "", fmt.Errorf("unknown parser %q (supported: auto, spring-boot, gin, fastapi, nestjs)", lang)
	}
}

func detectProjectSource(workDir string) (string, string) {
	for _, rel := range candidateSrcDirs {
		full := filepath.Join(workDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil || !info.IsDir() {
			continue
		}
		if detected, err := parser.Detect(full); err == nil && detected != "" {
			if rel == "." {
				return ".", detected
			}
			return "./" + rel, detected
		}
	}
	return "", ""
}

func detectSpecFile(workDir string) string {
	for _, rel := range candidateSpecFiles {
		full := filepath.Join(workDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err == nil && !info.IsDir() {
			return "./" + rel
		}
	}
	return ""
}

func renderInitConfig(lang, src, spec, specURL, apifoxProject string) string {
	var b strings.Builder
	b.WriteString("# DocSync configuration — generated by `docsync init`\n")
	b.WriteString("# Docs: https://docsync.tangchengxiang.win:8443\n\n")
	fmt.Fprintf(&b, "parser: %s # auto | spring-boot | gin | fastapi | nestjs\n", lang)
	fmt.Fprintf(&b, "src: %s\n", yamlQuoteIfNeeded(src))

	switch {
	case specURL != "":
		fmt.Fprintf(&b, "spec_url: %s\n", yamlQuoteIfNeeded(specURL))
	case apifoxProject != "":
		fmt.Fprintf(&b, "apifox_project: %q\n", apifoxProject)
		b.WriteString("# Set APIFOX_ACCESS_TOKEN in your environment (never commit tokens)\n")
	case spec != "":
		fmt.Fprintf(&b, "spec: %s\n", yamlQuoteIfNeeded(spec))
	default:
		b.WriteString("spec: ./openapi.yaml # or use spec_url / apifox_project below\n")
		b.WriteString("# spec_url: https://api.example.com/v3/api-docs\n")
		b.WriteString("# apifox_project: \"YOUR_PROJECT_ID\"\n")
	}

	b.WriteString("\nformat: text      # text | markdown | json\n")
	b.WriteString("fail_on: breaking # breaking | warning | none\n")
	b.WriteString("\nrules:\n")
	b.WriteString("  ignore_paths:\n")
	b.WriteString("    - /health\n")
	b.WriteString("    - /actuator/**\n")
	b.WriteString("  ignore_endpoints: []\n")
	b.WriteString("  ignore_fields:\n")
	b.WriteString("    - \"*.traceId\"\n")
	b.WriteString("  ignore_zombies: false\n")
	b.WriteString("  severity_overrides: {}\n")
	return b.String()
}

func yamlQuoteIfNeeded(s string) string {
	if strings.ContainsAny(s, " :#{}[]&*!|>'\"%@`") {
		return fmt.Sprintf("%q", s)
	}
	return s
}
