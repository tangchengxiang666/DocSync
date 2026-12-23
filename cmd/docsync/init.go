package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/i18n"
	"github.com/tangchengxiang666/DocSync/internal/parser"
)

type initOptions struct {
	workDir       string
	src           string
	lang          string
	spec          string
	specURL       string
	apifoxProject     string
	postmanCollection string
	yapiURL           string
	apipostProject    string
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
	cmd.Flags().StringVar(&opts.lang, "lang", "", "parser: auto, spring-boot, gin, fastapi, flask, django, aspnet, nestjs, express (auto-detected if omitted)")
	cmd.Flags().StringVar(&opts.spec, "spec", "", "local OpenAPI 3.0 file path")
	cmd.Flags().StringVar(&opts.specURL, "spec-url", "", "remote OpenAPI HTTP(S) URL")
	cmd.Flags().StringVar(&opts.apifoxProject, "apifox-project", "", "Apifox project ID")
	cmd.Flags().StringVar(&opts.postmanCollection, "postman-collection", "", "local Postman Collection path or remote UID")
	cmd.Flags().StringVar(&opts.yapiURL, "yapi-url", "", "YApi server root URL")
	cmd.Flags().StringVar(&opts.apipostProject, "apipost-project", "", "ApiPost project ID")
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
	if strings.TrimSpace(opts.postmanCollection) != "" {
		docCount++
	}
	if strings.TrimSpace(opts.yapiURL) != "" {
		docCount++
	}
	if strings.TrimSpace(opts.apipostProject) != "" {
		docCount++
	}
	if docCount > 1 {
		return fmt.Errorf("at most one document source flag may be specified (--spec, --spec-url, --apifox-project, --postman-collection, --yapi-url, --apipost-project)")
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

	// Resolve spec source (detect existing local OpenAPI file if none specified; never auto-create openapi.yaml)
	specVal := strings.TrimSpace(opts.spec)
	specURLVal := strings.TrimSpace(opts.specURL)
	apifoxVal := strings.TrimSpace(opts.apifoxProject)
	postmanVal := strings.TrimSpace(opts.postmanCollection)
	yapiVal := strings.TrimSpace(opts.yapiURL)
	apipostVal := strings.TrimSpace(opts.apipostProject)
	if docCount == 0 {
		if found := detectSpecFile(workDir); found != "" {
			specVal = found
		} else if found := detectPostmanCollection(workDir); found != "" {
			postmanVal = found
		}
	}

	content := renderInitConfig(resolvedLang, srcVal, specVal, specURLVal, apifoxVal, postmanVal, yapiVal, apipostVal)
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
	_, _ = fmt.Fprintln(out, i18n.T(uiLang, "init.next"))
	return nil
}

func normalizeInitLang(lang string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "auto":
		return "auto", nil
	case "spring-boot", "springboot", "java", "kotlin", "kt":
		return "spring-boot", nil
	case "gin", "go":
		return "gin", nil
	case "fastapi", "python", "py":
		return "fastapi", nil
	case "flask":
		return "flask", nil
	case "django", "drf":
		return "django", nil
	case "aspnet", "csharp", "cs", "asp.net":
		return "aspnet", nil
	case "nestjs", "nest", "ts", "typescript":
		return "nestjs", nil
	case "express", "js", "javascript":
		return "express", nil
	default:
		return "", fmt.Errorf("unknown parser %q (supported: auto, spring-boot, gin, fastapi, flask, django, aspnet, nestjs, express)", lang)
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

func detectPostmanCollection(workDir string) string {
	for _, root := range []string{".", "docs"} {
		pattern := filepath.Join(workDir, root, "*.postman_collection.json")
		matches, _ := filepath.Glob(pattern)
		if len(matches) > 0 {
			rel, err := filepath.Rel(workDir, matches[0])
			if err != nil {
				return matches[0]
			}
			return "./" + filepath.ToSlash(rel)
		}
	}
	return ""
}

func renderInitConfig(lang, src, spec, specURL, apifoxProject, postmanCollection, yapiURL, apipostProject string) string {
	var b strings.Builder
	b.WriteString("# =============================================================================\n")
	b.WriteString("# DocSync 配置文件（由 `docsync init` 自动生成）\n")
	b.WriteString("# 官方文档：https://docsync.tangchengxiang.win:8443\n")
	b.WriteString("# 优先级：命令行参数 > 本配置文件 > 内置默认值\n")
	b.WriteString("# =============================================================================\n\n")

	b.WriteString("# 1. 目标后端框架解析器\n")
	b.WriteString("#    可选值：auto（自动探测）| spring-boot | gin | fastapi | flask | django | aspnet | nestjs | express\n")
	fmt.Fprintf(&b, "parser: %s\n\n", lang)

	b.WriteString("# 2. 业务源码目录（相对路径以本配置文件所在目录为基准）\n")
	b.WriteString("#    示例：./src/main/java（Spring Boot）、./internal（Go）、./app（FastAPI/Flask）、./src（NestJS/Express）\n")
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
		b.WriteString("# 如需同步到指定模块或目录，取消下行注释并填入对应数字 ID：\n")
		b.WriteString("# apifox_module_id: 0       # 多模块项目的目标模块 ID\n")
		b.WriteString("# apifox_target_folder: 0   # 目标目录 ID（targetEndpointFolderId）\n")
		b.WriteString("# apifox_base_url: https://api.apifox.com # 私有化部署 Apifox 时填写\n")
		b.WriteString("# spec: ./openapi.yaml\n")
		b.WriteString("# spec_url: https://api.example.com/v3/api-docs\n")
	case spec != "":
		fmt.Fprintf(&b, "spec: %s\n", yamlQuoteIfNeeded(spec))
		b.WriteString("# spec_url: https://api.example.com/v3/api-docs\n")
		b.WriteString("# apifox_project: \"YOUR_PROJECT_ID\" # 需配合环境变量 APIFOX_ACCESS_TOKEN\n")
	case postmanCollection != "":
		fmt.Fprintf(&b, "postman_collection: %s\n", yamlQuoteIfNeeded(postmanCollection))
		b.WriteString("# 远程 Collection UID 模式需环境变量 POSTMAN_API_KEY\n")
	case yapiURL != "":
		fmt.Fprintf(&b, "yapi_url: %s\n", yamlQuoteIfNeeded(yapiURL))
		b.WriteString("# YAPI_TOKEN 环境变量；yapi_project / yapi_cat 等见官方文档\n")
	case apipostProject != "":
		fmt.Fprintf(&b, "apipost_project: %q\n", apipostProject)
		b.WriteString("# APIPOST_TOKEN 环境变量\n")
	default:
		b.WriteString("spec: ./openapi.yaml # 方式 A：本地 OpenAPI 3.0 JSON/YAML 文件\n")
		b.WriteString("# spec_url: https://api.example.com/v3/api-docs # 方式 B：远程 Swagger/OpenAPI URL\n")
		b.WriteString("# apifox_project: \"YOUR_PROJECT_ID\" # 方式 C：Apifox 项目 ID（需配合环境变量 APIFOX_ACCESS_TOKEN）\n")
		b.WriteString("# apifox_base_url: https://api.apifox.com # 私有化部署 Apifox 时填写\n")
		b.WriteString("# postman_collection: ./api.postman_collection.json # 或远程 Collection UID（POSTMAN_API_KEY）\n")
		b.WriteString("# yapi_url: https://yapi.company.com # YApi 根地址（YAPI_TOKEN）\n")
		b.WriteString("# apipost_project: \"YOUR_PROJECT_ID\" # ApiPost 项目（APIPOST_TOKEN）\n")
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
