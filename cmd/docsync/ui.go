package main

import (
	"fmt"
	"os"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/runner"
	"github.com/tangchengxiang666/DocSync/internal/tui"
)

func newUI() *cobra.Command {
	var sf sourceFlags
	var lang, configPath, exportPath string
	cmd := &cobra.Command{
		Use:          "ui",
		Short:        "Launch interactive terminal UI (TUI) to browse drift & sync patches",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			uiLangFlag, _ := cmd.Flags().GetString("ui-lang")
			if !isatty.IsTerminal(os.Stdout.Fd()) && !isatty.IsCygwinTerminal(os.Stdout.Fd()) {
				ul, _ := i18n.Resolve(uiLangFlag)
				return fmt.Errorf("%s", i18n.T(ul, "tui.not_tty"))
			}

			cfg, err := loadConfigFile(configPath)
			if err != nil {
				return err
			}
			if cfg != nil {
				applyConfigToFlags(cmd, &sf, cfg, false)
			}
			if !cmd.Flags().Changed("lang") && cfg != nil && cfg.Parser != "" {
				lang = cfg.Parser
			}
			if !cmd.Flags().Changed("ui-lang") && uiLangFlag == "" && cfg != nil && cfg.UILang != "" {
				uiLangFlag = cfg.UILang
			}
			uiLang, err := i18n.Resolve(uiLangFlag)
			if err != nil {
				return err
			}

			if sf.src == "" {
				return fmt.Errorf("--src is required (or set src in .docsyncrc.yaml)")
			}
			docFlags, err := sf.docSourceForCompare(false)
			if err != nil {
				return err
			}
			compareSrc := compareDocSource(docFlags)

			if lang == "" {
				lang = "auto"
			}
			code, scoped, err := runner.ParseCode(runner.ScanOptions{
				Src:         sf.src,
				Lang:        lang,
				GitDiffBase: sf.gitDiff,
				GitStaged:   sf.gitStaged,
			})
			if err != nil {
				return fmt.Errorf("parse source: %w", err)
			}
			doc, err := runner.LoadDoc(compareSrc)
			if err != nil {
				return fmt.Errorf("load spec: %w", err)
			}
			var rules diff.FilterRules
			if cfg != nil {
				rules = cfg.Rules.ToFilterRules()
			}
			rep := runner.CompareWithRules(code, doc, scoped, rules)

			return tui.Run(tui.Options{
				Version:       version,
				Code:          code,
				Report:        rep,
				Lang:          uiLang,
				ApifoxProject: sf.apifoxProject,
				ApifoxToken:   sf.apifoxToken,
				ApifoxBaseURL: sf.apifoxBaseURL,
				ExportPath:    exportPath,
			})
		},
	}
	sf.bind(cmd)
	cmd.Flags().StringVar(&lang, "lang", "", "parser: auto, spring-boot, gin, fastapi, nestjs")
	cmd.Flags().StringVar(&configPath, "config", "", "path to .docsyncrc.yaml")
	cmd.Flags().StringVar(&exportPath, "export", "docsync-patch.json", "default output file when pressing 'w' to export patch")
	return cmd
}
