package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/changelog"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/runner"
)

func validateChangelogFormat(format string) error {
	f := strings.ToLower(strings.TrimSpace(format))
	if f == "" || f == "markdown" || f == "json" {
		return nil
	}
	return fmt.Errorf("unsupported --format %q (use markdown or json)", format)
}

func newChangelog() *cobra.Command {
	var sf sourceFlags
	var output, format, webhook, webhookType string
	var lang, configPath string
	cmd := &cobra.Command{
		Use:          "changelog",
		Short:        "Generate frontend-facing API change notification from drift report",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			co, err := mergeChangelogOptions(cmd, &sf, configPath, lang)
			if err != nil {
				return err
			}
			return runChangelog(sf, co, output, format, webhook, webhookType, os.Stdout, os.Stderr)
		},
	}
	sf.bind(cmd)
	cmd.Flags().StringVar(&lang, "lang", "", "parser language (auto, spring-boot, gin, fastapi, flask, django, aspnet, nestjs, express)")
	cmd.Flags().StringVar(&configPath, "config", "", "path to .docsyncrc.yaml (default: discover upward)")
	cmd.Flags().StringVar(&format, "format", "markdown", "output format: markdown or json")
	cmd.Flags().StringVar(&output, "output", "", "write changelog to file (default stdout)")
	cmd.Flags().StringVar(&webhook, "webhook", "", "POST markdown summary to webhook URL")
	cmd.Flags().StringVar(&webhookType, "webhook-type", "generic", "webhook payload: generic, feishu, dingtalk, wecom")
	return cmd
}

func mergeChangelogOptions(cmd *cobra.Command, sf *sourceFlags, configPath, lang string) (checkOpts, error) {
	cfg, err := loadConfigFile(configPath)
	if err != nil {
		return checkOpts{}, err
	}
	co := checkOpts{lang: lang, rules: diff.FilterRules{}}
	uiLangFlag, _ := cmd.Flags().GetString("ui-lang")
	if cfg != nil {
		co = applyConfigToFlags(cmd, sf, cfg, false)
		if cmd.Flags().Changed("lang") {
			co.lang = lang
		}
		if cfg.UILang != "" {
			co.uiLang = cfg.UILang
		}
	} else if lang != "" {
		co.lang = lang
	}
	if cmd.Flags().Changed("ui-lang") || uiLangFlag != "" {
		co.uiLang = uiLangFlag
	}
	return co, nil
}

func runChangelog(sf sourceFlags, co checkOpts, output, format, webhook, webhookType string, out, errOut io.Writer) (err error) {
	docSrc, err := sf.docSourceForCompare(false)
	if err != nil {
		return err
	}
	lang := co.lang
	if lang == "" {
		lang = "auto"
	}
	code, doc, scoped, err := runner.LoadCodeAndDoc(runner.ScanOptions{
		Src: sf.src, Lang: lang, GitDiffBase: sf.gitDiff, GitStaged: sf.gitStaged, Files: sf.files,
	}, docSrc)
	if err != nil {
		return err
	}
	if err = validateChangelogFormat(format); err != nil {
		return err
	}
	rep := runner.CompareWithOptions(code, doc, diff.CompareOptions{
		Scoped: scoped, CheckDescriptions: sf.checkDescriptions,
	}, co.rules)
	chOpts := changelog.Options{Format: format}
	if strings.EqualFold(co.uiLang, "en") {
		chOpts.UILang = "en"
	} else {
		chOpts.UILang = "zh"
	}
	b, err := changelog.Generate(rep, chOpts)
	if err != nil {
		return err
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
	if _, err = w.Write(b); err != nil {
		return err
	}
	if webhook != "" {
		md := string(b)
		if strings.EqualFold(format, "json") {
			var mdB []byte
			mdB, err = changelog.Generate(rep, changelog.Options{Format: "markdown", UILang: chOpts.UILang})
			if err != nil {
				return err
			}
			md = string(mdB)
		}
		if err := changelog.PostWebhook(webhook, changelog.WebhookType(webhookType), md, nil); err != nil {
			return fmt.Errorf("webhook: %w", err)
		}
		fmt.Fprintln(errOut, "Webhook notification sent.")
	}
	return nil
}