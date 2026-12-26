package i18n

import (
	"fmt"
	"os"
	"strings"
)

// Lang represents a supported UI output language.
type Lang string

const (
	LangZH Lang = "zh"
	LangEN Lang = "en"
)

// Resolve determines the active output language.
// Precedence: explicit flag/config > DOCSYNC_LANG env > OS system language > en.
func Resolve(explicit string) (Lang, error) {
	raw := strings.TrimSpace(explicit)
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("DOCSYNC_LANG"))
	}
	if raw == "" || strings.EqualFold(raw, "auto") {
		return detectSystemLang(), nil
	}
	return Parse(raw)
}

// Parse normalizes an explicit language string.
func Parse(raw string) (Lang, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "zh", "zh-cn", "zh_cn", "zh-tw", "zh_tw", "cn", "chinese":
		return LangZH, nil
	case "en", "en-us", "en_us", "en-gb", "english":
		return LangEN, nil
	default:
		return "", fmt.Errorf("unknown ui-lang %q (supported: auto, zh, en)", raw)
	}
}

var messages = map[Lang]map[string]string{
	LangEN: {
		// Reporter summary
		"report.header":            "DocSync Report — Checked %d endpoints (%d drifted, %d breaking, %d warning, %d zombie)",
		"report.no_drift":          "No API drift detected.",
		"report.md_title":          "# DocSync Report",
		"report.md_summary":        "Checked **%d** endpoints — **%d** drifted (**%d** breaking, **%d** warning, **%d** zombie)",
		"report.md_col_severity":   "Severity",
		"report.md_col_endpoint":   "Endpoint",
		"report.md_col_path":       "Path",
		"report.md_col_detail":     "Detail",
		"report.type_changed":      "type changed (%s -> %s)",
		"report.missing_in_doc":    "endpoint exists in code, missing in OpenAPI spec",
		"report.missing_in_code":   "endpoint exists in doc, not found in code",
		"report.missing_field_doc": "(missing in doc)",
		"report.removed_from_code": "(removed from code)",
		"report.path_param_name":   "path parameter renamed",

		"diff.header":              "DocSync source contract diff (%s -> %s) — checked %d endpoints (%d drifted, %d breaking, %d warning)",
		"diff.md_title":            "DocSync source contract diff",
		"diff.md_summary":          "**%s → %s** — checked **%d** endpoints, **%d** drifted (**%d** breaking, **%d** warning)",
		"diff.endpoint_added":      "new endpoint (not in baseline)",
		"diff.endpoint_removed":    "endpoint removed in target revision",
		"diff.field_added":         "(added)",
		"diff.field_removed":       "(removed)",
		"export.done":              "Exported %d endpoint(s) to OpenAPI 3.0.3",

		// CLI init
		"init.created":             "Created %s (parser: %s, src: %s)",
		"init.spec_baseline":       "Generated baseline OpenAPI spec %s (%d endpoints extracted from source code)",
		"init.spec_template":       "Generated OpenAPI 3.0.3 template %s",
		"init.next":                "Next: run 'docsync check' (or 'docsync ui' for interactive TUI)",

		// CLI patch
		"patch.no_drift_skip":      "No drifted endpoints found; skipping Apifox sync.",
		"patch.apifox_dryrun":      "Apifox dry-run succeeded (%d endpoints in patch; no remote changes made)",
		"patch.apifox_synced":      "Synced %d endpoints to Apifox successfully.",

		// TUI
		"tui.title":                "DocSync Interactive TUI",
		"tui.stats":                "Checked %d  |  Drifted %d  |  BREAKING %d  |  WARNING %d  |  ZOMBIE %d",
		"tui.filter_all":           "All",
		"tui.filter_breaking":      "Breaking",
		"tui.filter_warning":       "Warning",
		"tui.filter_zombie":        "Zombie",
		"tui.endpoints":            "Endpoints (%d) · Selected %d",
		"tui.details":              "Drift Details",
		"tui.patch_preview":        "OpenAPI 3.0.3 Patch Preview",
		"tui.no_endpoints":         "No endpoints match the current filter.",
		"tui.no_selection_patch":   "Press Space to select endpoints (or 'a' to select all syncable endpoints) to preview patch.",
		"tui.search_prompt":        "Search path: ",
		"tui.help_bar":             "↑/↓ move · 0/1/2/3 filter · / search · space/a select · p patch · w export · m module/folder · s sync · l EN/中文 · q quit",
		"tui.exported":             "Exported patch (%d endpoints) to %s",
		"tui.nothing_selected":     "Select at least one non-zombie endpoint first (press Space or 'a').",
		"tui.apifox_not_configured": "Apifox sync requires --apifox-project (or apifox_project in .docsyncrc.yaml).",
		"tui.platform_not_configured": "%s sync is not configured (check CLI flags or .docsyncrc.yaml).",
		"tui.confirm_sync":         "Sync %d selected endpoints to %s (%s)? Press [y] confirm, [m] edit target, [n] cancel.",
		"tui.syncing":              "Syncing %d endpoints to %s...",
		"tui.edit_folder_prompt_platform": "Target folder/category for %s (Enter to save, Esc cancel): ",
		"tui.target_updated_platform": "Updated %s target: %s",
		"tui.edit_module_prompt":   "Apifox Module ID (Enter to keep/0=default, Esc cancel): ",
		"tui.edit_folder_prompt":   "Apifox Target Folder ID (Enter to keep/0=root, Esc cancel): ",
		"tui.target_updated":       "Updated Apifox target: module=%d, folder=%d",
		"tui.invalid_number":       "Invalid number %q (enter digits only, or empty for 0).",
		"tui.sync_cancelled":       "%s sync cancelled.",
		"tui.sync_ok":              "Successfully synced %d endpoints to %s!",
		"tui.sync_err":             "%s sync failed: %v",
		"tui.not_tty":              "docsync ui requires an interactive terminal (TTY). Use 'docsync check' in CI or pipes.",

		// Progress bar
		"progress.parse":            "Scanning source code...",
		"progress.load":             "Loading OpenAPI / Apifox spec...",
		"progress.diff":             "Comparing API contracts...",
		"route.approx":                "Approximate route at %s:%d. Check the path and parameter names before syncing.",
		"patch.no_matching_endpoints": "--endpoints filter (%s) matched 0 drifted endpoints (check path/method spelling or endpoint may have no drift)",
	},
	LangZH: {
		// Reporter summary
		"report.header":            "DocSync 漂移报告 — 共检测 %d 个端点（%d 处漂移，%d 破坏性，%d 警告，%d 僵尸接口）",
		"report.no_drift":          "未检测到 API 漂移，代码与文档完全一致。",
		"report.md_title":          "# DocSync 漂移报告",
		"report.md_summary":        "共检测 **%d** 个端点 — **%d** 处漂移（**%d** 破坏性，**%d** 警告，**%d** 僵尸接口）",
		"report.md_col_severity":   "级别",
		"report.md_col_endpoint":   "端点",
		"report.md_col_path":       "字段路径",
		"report.md_col_detail":     "变更详情",
		"report.type_changed":      "类型变更 (%s -> %s)",
		"report.missing_in_doc":    "代码中新增接口，OpenAPI 文档缺失",
		"report.missing_in_code":   "僵尸接口：文档中存在但代码中未找到",
		"report.missing_field_doc": "（文档缺失）",
		"report.removed_from_code": "（代码已删除）",
		"report.path_param_name":   "路径参数名不一致",

		"diff.header":              "DocSync 源码契约对比 (%s -> %s) — 共检测 %d 个端点（%d 处漂移，%d 破坏性，%d 警告）",
		"diff.md_title":            "DocSync 源码契约对比",
		"diff.md_summary":          "**%s → %s** — 共检测 **%d** 个端点，**%d** 处漂移（**%d** 破坏性，**%d** 警告）",
		"diff.endpoint_added":      "新增接口（基线版本中不存在）",
		"diff.endpoint_removed":    "接口在当前版本中已删除",
		"diff.field_added":         "（新增字段）",
		"diff.field_removed":       "（已移除字段）",
		"export.done":              "已导出 %d 个接口为 OpenAPI 3.0.3 契约",

		// CLI init
		"init.created":             "已生成配置文件 %s（解析器：%s，源码目录：%s）",
		"init.spec_baseline":       "已从当前源码静态提取生成初始 OpenAPI 基线文档 %s（共 %d 个接口）",
		"init.spec_template":       "已生成带中文注释的 OpenAPI 3.0.3 示例模板 %s",
		"init.next":                "下一步：运行 'docsync check' 检测漂移，或运行 'docsync ui' 进入交互式 TUI 界面",

		// CLI patch
		"patch.no_drift_skip":      "未检测到漂移端点，已跳过 Apifox 同步。",
		"patch.apifox_dryrun":      "Apifox 预览模式完成（补丁包含 %d 个端点，未执行远端写入）",
		"patch.apifox_synced":      "已安全同步 %d 个变动端点到 Apifox。",

		// TUI
		"tui.title":                "DocSync 交互式终端 (TUI)",
		"tui.stats":                "已检测 %d  |  漂移 %d  |  破坏性 %d  |  警告 %d  |  僵尸 %d",
		"tui.filter_all":           "全部",
		"tui.filter_breaking":      "破坏性",
		"tui.filter_warning":       "警告",
		"tui.filter_zombie":        "僵尸",
		"tui.endpoints":            "端点列表 (%d) · 已勾选 %d",
		"tui.details":              "字段漂移详情",
		"tui.patch_preview":        "OpenAPI 3.0.3 增量补丁预览",
		"tui.no_endpoints":         "当前筛选条件下没有匹配的端点。",
		"tui.no_selection_patch":   "按空格键勾选端点（或按 'a' 全选可同步端点）即可实时预览增量补丁。",
		"tui.search_prompt":        "搜索路径：",
		"tui.help_bar":             "↑/↓ 移动 · 0/1/2/3 筛选 · / 搜索 · 空格/a 勾选 · p 补丁预览 · w 导出 · m 模块/目录 · s 同步 · l 切中英文 · q 退出",
		"tui.exported":             "已导出增量补丁（%d 个端点）至 %s",
		"tui.nothing_selected":     "请先勾选至少一个非僵尸端点（按空格键或 'a' 全选）。",
		"tui.apifox_not_configured": "同步 Apifox 需配置 --apifox-project（或在 .docsyncrc.yaml 中填写 apifox_project）。",
		"tui.platform_not_configured": "未配置 %s 同步目标（请检查 CLI 参数或 .docsyncrc.yaml）。",
		"tui.confirm_sync":         "确认将已勾选的 %d 个端点增量同步到 %s（%s）？按 [y] 确认，[m] 设置目录/分类，[n] 取消。",
		"tui.syncing":              "正在将 %d 个端点增量同步到 %s...",
		"tui.edit_folder_prompt_platform": "%s 目标目录/分类（Enter 保存，Esc 取消）：",
		"tui.target_updated_platform": "已更新 %s 目标：%s",
		"tui.edit_module_prompt":   "输入 Apifox 模块 ID（留空/0 为默认模块，回车继续，Esc 取消）：",
		"tui.edit_folder_prompt":   "输入 Apifox 目标目录 ID（留空/0 为根目录，回车保存，Esc 取消）：",
		"tui.target_updated":       "已更新 Apifox 同步目标：模块=%d，目录=%d",
		"tui.invalid_number":       "无效的数字 ID %q（请仅输入数字，或留空表示 0）。",
		"tui.sync_cancelled":       "已取消 %s 同步。",
		"tui.sync_ok":              "已成功将 %d 个端点同步到 %s！",
		"tui.sync_err":             "%s 同步失败：%v",
		"tui.not_tty":              "docsync ui 需要在交互式终端 (TTY) 中运行；CI 或管道请使用 'docsync check'。",

		// Progress bar
		"progress.parse":            "正在静态扫描源码...",
		"progress.load":             "正在加载 OpenAPI / Apifox 文档...",
		"progress.diff":             "正在对比接口契约漂移...",
		"route.approx":                "路由 %s:%d 使用了近似路径，同步前请核对路径和参数名。",
		"patch.no_matching_endpoints": "--endpoints 筛选条件 (%s) 未匹配到任何漂移端点（请检查请求方法/路径拼写，或该端点当前无漂移）",
	},
}

// T formats a localized message by key.
func T(lang Lang, key string, args ...any) string {
	table, ok := messages[lang]
	if !ok {
		table = messages[LangEN]
	}
	tpl, ok := table[key]
	if !ok {
		tpl = messages[LangEN][key]
		if tpl == "" {
			return key
		}
	}
	if len(args) == 0 {
		return tpl
	}
	return fmt.Sprintf(tpl, args...)
}
