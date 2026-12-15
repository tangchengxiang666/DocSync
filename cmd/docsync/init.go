package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser"
	"github.com/tangchengxiang666/DocSync/internal/patch"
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
	uiLang        string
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
			opts.uiLang, _ = cmd.Flags().GetString("ui-lang")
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
	uiLang, err := i18n.Resolve(opts.uiLang)
	if err != nil {
		return err
	}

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

	// Resolve spec source; when using local spec and none exists, generate an OpenAPI 3.0.3 template (or baseline from code)
	specVal := strings.TrimSpace(opts.spec)
	specURLVal := strings.TrimSpace(opts.specURL)
	apifoxVal := strings.TrimSpace(opts.apifoxProject)
	createdSpec := ""
	createdFromCode := 0
	if docCount == 0 {
		if found := detectSpecFile(workDir); found != "" {
			specVal = found
		} else {
			specVal = "./openapi.yaml"
		}
	}
	if specURLVal == "" && apifoxVal == "" && specVal != "" {
		specFullPath := specVal
		if !filepath.IsAbs(specFullPath) {
			specFullPath = filepath.Join(workDir, filepath.FromSlash(specFullPath))
		}
		if _, err := os.Stat(specFullPath); os.IsNotExist(err) {
			probeSrc := srcVal
			if !filepath.IsAbs(probeSrc) {
				probeSrc = filepath.Join(workDir, filepath.FromSlash(probeSrc))
			}
			specContent, epCount := buildInitialSpec(workDir, probeSrc, resolvedLang)
			if sdir := filepath.Dir(specFullPath); sdir != "" && sdir != "." {
				if err := os.MkdirAll(sdir, 0o755); err != nil {
					return fmt.Errorf("create spec directory: %w", err)
				}
			}
			if err := os.WriteFile(specFullPath, []byte(specContent), 0o644); err != nil {
				return fmt.Errorf("write spec template: %w", err)
			}
			createdSpec = specVal
			createdFromCode = epCount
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
	_, _ = fmt.Fprintln(out, i18n.T(uiLang, "init.created", displayPath, resolvedLang, srcVal))
	if createdSpec != "" {
		if createdFromCode > 0 {
			_, _ = fmt.Fprintln(out, i18n.T(uiLang, "init.spec_baseline", createdSpec, createdFromCode))
		} else {
			_, _ = fmt.Fprintln(out, i18n.T(uiLang, "init.spec_template", createdSpec))
		}
	}
	_, _ = fmt.Fprintln(out, i18n.T(uiLang, "init.next"))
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
	b.WriteString("# =============================================================================\n")
	b.WriteString("# DocSync 配置文件（由 `docsync init` 自动生成）\n")
	b.WriteString("# 官方文档：https://docsync.tangchengxiang.win:8443\n")
	b.WriteString("# 优先级：命令行参数 > 本配置文件 > 内置默认值\n")
	b.WriteString("# =============================================================================\n\n")

	b.WriteString("# 1. 目标后端框架解析器\n")
	b.WriteString("#    可选值：auto（自动探测）| spring-boot | gin | fastapi | nestjs\n")
	fmt.Fprintf(&b, "parser: %s\n\n", lang)

	b.WriteString("# 2. 业务源码目录（相对路径以本配置文件所在目录为基准）\n")
	b.WriteString("#    示例：./src/main/java（Spring Boot）、./internal（Go）、./app（FastAPI）、./src（NestJS）\n")
	fmt.Fprintf(&b, "src: %s\n\n", yamlQuoteIfNeeded(src))

	b.WriteString("# 3. 文档源配置（spec / spec_url / apifox_project 三选一，请仅保留你使用的一种）\n")
	switch {
	case specURL != "":
		fmt.Fprintf(&b, "spec_url: %s\n", yamlQuoteIfNeeded(specURL))
		b.WriteString("# spec: ./openapi.yaml\n")
		b.WriteString("# apifox_project: \"YOUR_PROJECT_ID\"\n")
	case apifoxProject != "":
		fmt.Fprintf(&b, "apifox_project: %q\n", apifoxProject)
		b.WriteString("# 注意：请通过环境变量 APIFOX_ACCESS_TOKEN 传入 Apifox Token，切勿明文写入仓库\n")
		b.WriteString("# 如为私有化部署 Apifox，可取消下一行注释并填写自定义地址：\n")
		b.WriteString("# apifox_base_url: https://api.apifox.com\n")
		b.WriteString("# spec: ./openapi.yaml\n")
		b.WriteString("# spec_url: https://api.example.com/v3/api-docs\n")
	case spec != "":
		fmt.Fprintf(&b, "spec: %s\n", yamlQuoteIfNeeded(spec))
		b.WriteString("# spec_url: https://api.example.com/v3/api-docs\n")
		b.WriteString("# apifox_project: \"YOUR_PROJECT_ID\" # 需配合环境变量 APIFOX_ACCESS_TOKEN\n")
	default:
		b.WriteString("spec: ./openapi.yaml # 方式 A：本地 OpenAPI 3.0 JSON/YAML 文件\n")
		b.WriteString("# spec_url: https://api.example.com/v3/api-docs # 方式 B：远程 Swagger/OpenAPI URL\n")
		b.WriteString("# apifox_project: \"YOUR_PROJECT_ID\" # 方式 C：Apifox 项目 ID（需配合环境变量 APIFOX_ACCESS_TOKEN）\n")
		b.WriteString("# apifox_base_url: https://api.apifox.com # 私有化部署 Apifox 时填写\n")
	}

	b.WriteString("\n# 4. 报告输出格式：text（终端彩色）| markdown（适合 PR 评论）| json\n")
	b.WriteString("format: text\n\n")

	b.WriteString("# 5. CI 失败退出码（exit 1）触发阈值\n")
	b.WriteString("#    breaking（仅破坏性变更阻断，推荐）| warning（任意漂移或僵尸接口均阻断）| none（仅输出报告不阻断）\n")
	b.WriteString("fail_on: breaking\n\n")

	b.WriteString("# 6. 自定义过滤与严重度覆盖规则\n")
	b.WriteString("rules:\n")
	b.WriteString("  # 忽略指定路径（支持通配符：* 匹配单段，** 匹配跨段）\n")
	b.WriteString("  ignore_paths:\n")
	b.WriteString("    - /health\n")
	b.WriteString("    - /actuator/**\n")
	b.WriteString("    # - /internal/**\n\n")

	b.WriteString("  # 忽略指定端点（格式：\"METHOD /path\"，如 \"GET /metrics\"）\n")
	b.WriteString("  ignore_endpoints: []\n")
	b.WriteString("    # - \"GET /metrics\"\n\n")

	b.WriteString("  # 忽略特定字段（支持 *.字段名 匹配任意嵌套层级与数组，或完整路径如 response.200.timestamp）\n")
	b.WriteString("  ignore_fields:\n")
	b.WriteString("    - \"*.traceId\"\n")
	b.WriteString("    # - \"response.200.timestamp\"\n\n")

	b.WriteString("  # 是否忽略文档中存在但代码已删除的僵尸接口（true = 忽略，false = 报告 ZOMBIE）\n")
	b.WriteString("  ignore_zombies: false\n\n")

	b.WriteString("  # 按变更类型覆盖严重级别（可选目标值：breaking | warning | ignore）\n")
	b.WriteString("  # 可覆盖类型：added | removed | type_changed | required_changed | missing_in_doc | missing_in_code | path_param_name\n")
	b.WriteString("  severity_overrides: {}\n")
	b.WriteString("    # path_param_name: ignore\n")
	b.WriteString("    # missing_in_doc: breaking\n")
	return b.String()
}

func yamlQuoteIfNeeded(s string) string {
	if strings.ContainsAny(s, " :#{}[]&*!|>'\"%@`") {
		return fmt.Sprintf("%q", s)
	}
	return s
}

// buildInitialSpec generates an initial OpenAPI 3.0.3 YAML document.
// If source code under srcDir yields endpoints, it generates a baseline spec from code;
// otherwise it returns a well-commented OpenAPI 3.0.3 starter template.
func buildInitialSpec(workDir, srcDir, lang string) (string, int) {
	title := filepath.Base(workDir)
	if title == "" || title == "." || title == string(filepath.Separator) {
		title = "DocSync Project"
	}
	if info, err := os.Stat(srcDir); err == nil && info.IsDir() {
		if p, _, err := parser.Resolve(lang, srcDir); err == nil {
			if code, err := p.Parse(srcDir); err == nil && code != nil && len(code.Endpoints) > 0 {
				rep := diff.Compare(code, &ir.Contract{})
				if raw, sum, err := patch.Generate(code, rep, patch.Options{
					Format:  "yaml",
					Title:   title + " API",
					Version: "1.0.0",
				}); err == nil && sum != nil && sum.Count > 0 {
					header := "# =============================================================================\n" +
						"# 由 `docsync init` 根据当前源码静态扫描自动生成的初始 OpenAPI 3.0.3 基线文档\n" +
						"# 共提取 " + fmt.Sprintf("%d", sum.Count) + " 个接口，后续改代码后可直接运行 `docsync check` 检测漂移\n" +
						"# =============================================================================\n\n"
					return header + string(raw), sum.Count
				}
			}
		}
	}
	return renderOpenAPITemplate(title + " API"), 0
}

func renderOpenAPITemplate(title string) string {
	return fmt.Sprintf(`# =============================================================================
# OpenAPI 3.0.3 文档模板（由 docsync init 自动生成）
# 说明：本地未检测到现有 OpenAPI / Swagger 文件，已生成标准示例模板供参考。
# 请按你的实际接口修改 paths，或在 .docsyncrc.yaml 中切换为 spec_url / apifox_project。
# =============================================================================

openapi: 3.0.3
info:
  title: %s
  version: 1.0.0
  description: API specification managed with DocSync

paths:
  # 示例接口：可按实际路由与请求/响应结构替换或删除
  /api/v1/example/{id}:
    get:
      summary: 示例查询接口
      parameters:
        - name: id
          in: path
          required: true
          description: 资源 ID
          schema:
            type: string
      responses:
        "200":
          description: OK
          content:
            application/json:
              schema:
                type: object
                properties:
                  code:
                    type: integer
                  message:
                    type: string
`, title)
}
