package main

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/runner"
)

func newExport() *cobra.Command {
	var sf sourceFlags
	var output, format string
	var endpoints []string
	var lang, configPath string
	cmd := &cobra.Command{
		Use:          "export",
		Short:        "Export OpenAPI 3.0 contract from source code (no doc source required)",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			co, err := mergeExportOptions(cmd, &sf, configPath, lang)
			if err != nil {
				return err
			}
			return runExport(sf, co, output, format, endpoints, os.Stdout, os.Stderr)
		},
	}
	sf.bindPartial(cmd)
	cmd.Flags().StringVar(&lang, "lang", "", "parser language")
	cmd.Flags().StringVar(&configPath, "config", "", "path to .docsyncrc.yaml")
	cmd.Flags().StringVar(&output, "output", "", "write export to file (default stdout)")
	cmd.Flags().StringVar(&format, "format", "json", "export format: json or yaml")
	cmd.Flags().StringArrayVar(&endpoints, "endpoints", nil, "filter endpoints (e.g. POST /api/foo)")
	return cmd
}

func mergeExportOptions(cmd *cobra.Command, sf *sourceFlags, configPath, lang string) (checkOpts, error) {
	cfg, err := loadConfigFile(configPath)
	if err != nil {
		return checkOpts{}, err
	}
	co := checkOpts{lang: lang}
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

func runExport(sf sourceFlags, co checkOpts, output, format string, endpoints []string, out, errOut io.Writer) error {
	if sf.src == "" {
		return fmt.Errorf("src is required (flag --src or .docsyncrc.yaml)")
	}
	lang := co.lang
	if lang == "" {
		lang = "auto"
	}
	code, _, err := runner.ParseCode(runner.ScanOptions{
		Src: sf.src, Lang: lang, Files: sf.files, AllowEmptyFiles: true,
	})
	if err != nil {
		return err
	}
	switch format {
	case "json", "yaml", "yml":
	default:
		return fmt.Errorf("unknown format %q", format)
	}
	b, sum, err := patch.Export(code, patch.Options{Format: format, Endpoints: endpoints})
	if err != nil {
		return err
	}
	w := out
	if output != "" {
		f, err := os.Create(output)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	if _, err := w.Write(b); err != nil {
		return err
	}
	uiLang, err := i18n.Resolve(co.uiLang)
	if err != nil {
		return err
	}
	warnApproximateRoutes(errOut, uiLang, code)
	if sum != nil && output != "" {
		fmt.Fprintf(os.Stderr, "%s\n", i18n.T(uiLang, "export.done", sum.Count))
	}
	return nil
}

// One warning per source location, including when a route expands to many
// variants. Keep JSON/YAML and machine-readable reports on stdout clean.
func warnApproximateRoutes(w io.Writer, lang i18n.Lang, c *ir.Contract) {
	if w == nil || c == nil {
		return
	}
	seen := map[string]bool{}
	for _, ep := range c.Endpoints {
		if !ep.RouteApproximate {
			continue
		}
		message := i18n.T(lang, "route.approx", ep.SourceFile, ep.Line)
		if !seen[message] {
			fmt.Fprintln(w, message)
			seen[message] = true
		}
	}
}
