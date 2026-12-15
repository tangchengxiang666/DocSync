package main

import (
	"fmt"
	"os"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/progress"
	"github.com/tangchengxiang666/DocSync/internal/runner"
	"github.com/tangchengxiang666/DocSync/internal/tui"
)

func newUI() *cobra.Command {
	var sf sourceFlags
	var lang, configPath, exportPath string
	var targetFolder int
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
			if !cmd.Flags().Changed("target-folder") && cfg != nil && cfg.ApifoxTargetFolder > 0 {
				targetFolder = cfg.ApifoxTargetFolder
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
			bar := progress.NewStderr(3)
			defer bar.Done()

			bar.Step(1, i18n.T(uiLang, "progress.parse"))
			code, scoped, err := runner.ParseCode(runner.ScanOptions{
				Src:         sf.src,
				Lang:        lang,
				GitDiffBase: sf.gitDiff,
				GitStaged:   sf.gitStaged,
			})
			if err != nil {
				return fmt.Errorf("parse source: %w", err)
			}
			bar.Step(2, i18n.T(uiLang, "progress.load"))
			doc, err := runner.LoadDoc(compareSrc)
			if err != nil {
				return fmt.Errorf("load spec: %w", err)
			}
			bar.Step(3, i18n.T(uiLang, "progress.diff"))
			var rules diff.FilterRules
			if cfg != nil {
				rules = cfg.Rules.ToFilterRules()
			}
			rep := runner.CompareWithRules(code, doc, scoped, rules)
			bar.Done()

			return tui.Run(tui.Options{
				Version:            version,
				Code:               code,
				Doc:                doc,
				Report:             rep,
				Lang:               uiLang,
				ApifoxProject:      sf.apifoxProject,
				ApifoxModuleID:     sf.apifoxModule,
				ApifoxTargetFolder: targetFolder,
				ApifoxToken:        sf.apifoxToken,
				ApifoxBaseURL:      sf.apifoxBaseURL,
				ExportPath:         exportPath,
			})
		},
	}
	sf.bind(cmd)
	cmd.Flags().StringVar(&lang, "lang", "", "parser: auto, spring-boot, gin, fastapi, nestjs")
	cmd.Flags().StringVar(&configPath, "config", "", "path to .docsyncrc.yaml")
	cmd.Flags().IntVar(&targetFolder, "target-folder", 0, "Apifox target folder id when syncing from TUI")
	cmd.Flags().StringVar(&exportPath, "export", "docsync-patch.json", "default output file when pressing 'w' to export patch")
	return cmd
}
