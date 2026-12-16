# DocSync

简体中文 | [English](./README.en.md)

[![Release](https://img.shields.io/github/v/release/tangchengxiang666/DocSync)](https://github.com/tangchengxiang666/DocSync/releases)
[![CI](https://github.com/tangchengxiang666/DocSync/actions/workflows/ci.yml/badge.svg)](https://github.com/tangchengxiang666/DocSync/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](./LICENSE)

**检查后端代码与 OpenAPI / Swagger / Apifox 文档是否一致，并将变动接口一键安全同步回 Apifox。**

无需启动服务，纯静态扫描控制器与 DTO/VO，自动拦截破坏性变更（字段改类型、删响应字段、新增必填参）并生成最小增量 OpenAPI 补丁；支持 **Spring Boot (Java & Kotlin)** / **Gin** / **FastAPI** / **Flask** / **NestJS** / **Express**，以及 **Swagger 2.0 / OpenAPI 3.0 & 3.1**，提供 CLI、交互式 TUI、CI 门禁、MCP Server 与开源 [JetBrains 全家桶插件](https://github.com/tangchengxiang666/DocSync-JetBrains)。

![DocSync 端到端演示：代码变更 -> 漂移检测 -> 增量补丁 -> 同步 Apifox](./docs/assets/demo-workflow.svg)

## 核心能力

- **纯 Go、零 CGO、多语言覆盖**：支持 **Spring Boot (Java & Kotlin)** / **Gin (Go)** / **FastAPI (Python)** / **Flask (Python)** / **NestJS (TypeScript)** / **Express (JS/TS)**（`--lang auto` 自动探测），内置 `WalkDir` 多核并发解析、本地 AST 持久化缓存、源码与远程文档并发拉取及 Apifox 短期导出缓存
- **Swagger 2.0 / OpenAPI 3.0 / OpenAPI 3.1 全兼容**：支持 `basePath`、`in: body`/`formData`、`type: ["string", "null"]`、`anyOf`/`oneOf` 可空联合与 `$ref` 同级描述
- **准确度评测基准（`eval/`）**：仓库内置跨语言、跨规范自动化评测集（`go test -v ./eval/...`），持续量化验证路由识别与漂移检测 Precision / Recall / F1
- **多文档源 & 全局请求头智能识别**：支持本地 OpenAPI 3.0、远程 URL 与 Apifox 项目；自动忽略未在 Controller 声明的全局/鉴权请求头误报，并在回写时保留原有 Header
- **三级漂移门禁**：按 `Method + 路径模板` 递归对比入参与响应体，自动分级 `BREAKING`（破坏性）/ `WARNING`（警告）/ `ZOMBIE`（僵尸接口）
- **精准增量扫描**：`--git-diff` / `--git-staged` / `--file` 仅扫描受影响 Controller（含 DTO/VO 反向依赖追踪）
- **智能增量补丁（`patch`）**：自动提取 4 层字段与接口中文说明（`@Schema` / `@Operation` / JavaDoc / 注释 + 保留原文档 + MCP 补全），自动复用 `components.schemas` + `$ref` 共享数据模型，支持按 `--apifox-module` 与 `--target-folder` 安全回写 Apifox
- **交互式 TUI（`ui`）**：Bubble Tea 交互式终端界面，支持分级筛选、搜索、补丁预览、在线切换目标模块/目录与带进度条同步
- **开源 JetBrains 全家桶插件（[DocSync-JetBrains](https://github.com/tangchengxiang666/DocSync-JetBrains)）**：IntelliJ IDEA / GoLand / PyCharm / WebStorm 行号旁 Gutter 图标一键同步/预览 + 底部可视化接口比对面板 + 双击直达接口与 DTO/VO 字段源码 + 多模块自动分组同步
- **原生 MCP Server（`mcp`）**：stdio MCP Server，供 Cursor / Claude / Codex 自动检测并补齐文档
- **中英文自动适配**：所有命令、报告与 TUI 均自动识别系统语言，支持 `--ui-lang zh|en` 显式切换

## 端到端演示（基于 `examples/spring-boot-demo`）

假设你在后端改了 3 件事，但还没改 Apifox / OpenAPI 文档：
1. `PageQueryDTO.startTime` 从 `Long` 改为 `String`（破坏性变更）
2. `ReportPageVO` 新增响应字段 `auditorAvatarId`
3. `ReportController` 新增 `POST /social/report/export`，下线旧接口 `DELETE /social/report/legacy`

### 第一步：检测漂移（`docsync check`）

```text
DocSync 漂移报告 — 共检测 4 个端点（3 处漂移，1 破坏性，1 警告，1 僵尸接口）

[BREAKING] POST /social/report/page
  ~ requestBody.startTime: 类型变更 (integer -> string)
  + response.200.data.list[].auditorAvatarId （文档缺失）

[WARNING]  POST /social/report/export
  + 代码中新增接口，OpenAPI 文档缺失

[ZOMBIE]   DELETE /social/report/legacy
  - 僵尸接口：文档中存在但代码中未找到
```
> 检测到 `BREAKING` 时默认返回退出码 `1`，可直接作为 PR / CI 门禁阻断。

### 第二步：生成增量补丁（`docsync patch`）

只包含发生漂移的 2 个接口，并自动提取可复用的 `components.schemas` + `$ref`（严格不包含未改动接口）：

```json
{
  "openapi": "3.0.3",
  "paths": {
    "/social/report/page": { "post": { "requestBody": { "content": { "application/json": { "schema": { "$ref": "#/components/schemas/PageQueryDTO" } } } } } },
    "/social/report/export": { "post": { "requestBody": { "content": { "application/json": { "schema": { "$ref": "#/components/schemas/PageQueryDTO" } } } } } }
  },
  "components": {
    "schemas": {
      "PageQueryDTO": { "type": "object", "properties": { "startTime": { "type": "string" }, "pageNo": { "type": "integer" }, "pageSize": { "type": "integer" } } },
      "ReportPageVO": { "type": "object", "properties": { "id": { "type": "integer" }, "title": { "type": "string" }, "auditorAvatarId": { "type": "integer" } } }
    }
  }
}
```

### 第三步：一键安全同步回 Apifox（`docsync patch --sync-apifox`）

```bash
docsync patch --src ./src/main/java --apifox-project 7319597 --sync-apifox --apifox-overwrite AUTO_MERGE
```
- `POST /social/report/page` 的 `startTime` 更新为 `string`，响应补齐 `auditorAvatarId`；
- `POST /social/report/export` 自动创建并复用 `PageQueryDTO` 数据模型；
- 其余未变动接口 0 覆盖，Apifox 里原有的鉴权 Header 与手写描述按覆盖策略安全保留；再次执行 `docsync check` 归零。

## 零源码安装（推荐）

无需下载源代码，任选以下一种方式即可直接使用：

### 方式一：一键安装预编译二进制（支持 Windows / macOS / Linux）

```bash
# macOS / Linux
curl -fsSL https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.sh | sh
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.ps1 | iex
```

也可直接前往 [GitHub Releases](https://github.com/tangchengxiang666/DocSync/releases) 手动下载对应平台的单二进制压缩包。

### 方式二：Go 一行安装

```bash
go install github.com/tangchengxiang666/DocSync/cmd/docsync@latest
```

### 方式三：Docker 运行（无需安装任何本地环境）

```bash
docker run --rm -v "$PWD:/work" -w /work \
  ghcr.io/tangchengxiang666/docsync:latest check \
  --src ./src/main/java --spec ./openapi.yaml
```

### 验证安装

```bash
docsync --version
```

## 10 秒体验

```bash
docsync check \
  --src examples/spring-boot-demo/src/main/java \
  --spec examples/spring-boot-demo/openapi.yaml \
  --format text --no-color
```

示例工程故意包含 1 处 Breaking、1 处 Warning、1 处 Zombie，以及 1 个完全一致端点。

## 命令

```text
docsync init   # 自动探测项目框架与已有文档，仅生成 .docsyncrc.yaml
docsync check  --src <目录> (--spec | --spec-url | --apifox-project) [选项]
docsync patch  --src <目录> (--spec | --spec-url | --apifox-project) [选项]
docsync ui     # 启动交互式终端界面 (TUI)：筛选/搜索漂移、预览补丁与一键同步 Apifox
docsync mcp    # 启动 MCP Server（stdio）
```

> **多语言输出**：所有命令均自动适配系统语言（中文 / 英文），也可通过全局参数 `--ui-lang zh|en` 或环境变量 `DOCSYNC_LANG=zh|en` 显式指定。

### check / patch 共用参数

| 参数 | 说明 |
|------|------|
| `--src` | 源码根目录（可在 `.docsyncrc.yaml` 中配置） |
| `--lang` | 解析器：`auto`（默认）、`spring-boot`、`gin`、`fastapi`、`flask`、`nestjs`、`express` |
| `--config` | 显式指定 `.docsyncrc.yaml`（默认从当前目录向上发现） |
| `--spec` | 本地 OpenAPI 文件（与 `--spec-url` / `--apifox-project` 三选一） |
| `--spec-url` | 远程 OpenAPI URL（http/https） |
| `--spec-header` | 拉取 URL 时附加 Header（`Key:Value`，可重复） |
| `--apifox-project` | Apifox 项目 ID |
| `--apifox-module` | Apifox 目标模块 ID（多模块项目可选） |
| `--apifox-token` | Apifox Token（或环境变量 `APIFOX_ACCESS_TOKEN`） |
| `--apifox-base-url` | Apifox API 基址（默认 `https://api.apifox.com`） |
| `--git-diff` | 与指定 git ref 对比的增量扫描 |
| `--git-staged` | 仅扫描暂存区变更 |
| `--file` | 仅扫描指定源码文件（可重复传，配合 IDE 单接口秒级同步） |
| `--cache-ttl` / `--no-cache` | Apifox 导出本地短期缓存 TTL（默认 45 秒；同步写入后自动失效） |

### patch 专用

| 参数 | 默认 | 说明 |
|------|------|------|
| `--output` | stdout | 补丁输出路径 |
| `--format` | `json` | `json` / `yaml` |
| `--endpoints` | 全部漂移 | 过滤端点，如 `POST /social/report/page` |
| `--sync-apifox` | `false` | 将补丁导入 Apifox |
| `--target-folder` | | Apifox 目标目录 ID |
| `--dry-run` | `false` | 仅预览 Apifox 导入 |

### check 专用

| 参数 | 默认 | 说明 |
|------|------|------|
| `--format` | `text` | `text` / `markdown` / `json` |
| `--fail-on` | `breaking` | `breaking` / `warning` / `none` |
| `--no-color` | `false` | 关闭终端彩色输出 |

**退出码**：`0` 未触发阈值；`1` 触发 `--fail-on`；`2` 参数或运行错误。

## Apifox 与增量补丁

```bash
export APIFOX_ACCESS_TOKEN="APS-xxxxxxxx"

# 对比（从 Apifox 导出 OpenAPI）
docsync check --src ./src/main/java --apifox-project YOUR_PROJECT_ID

# 生成增量补丁并预览导入（不写入）
docsync patch --src ./src/main/java --spec ./openapi.yaml --sync-apifox \
  --apifox-project YOUR_PROJECT_ID --dry-run
```

## 增量 git diff

```bash
docsync check --src ./src/main/java --spec ./openapi.yaml --git-diff origin/main
docsync check --src ./src/main/java --spec ./openapi.yaml --git-staged
```

## `.docsyncrc.yaml`

在已有项目根目录运行 `docsync init` 即可自动探测框架与 OpenAPI 文件并生成 `.docsyncrc.yaml`（也支持 `docsync init --apifox-project YOUR_PROJECT_ID`）：

```bash
docsync init
docsync check
```

配置示例：

```yaml
parser: auto            # auto | spring-boot | gin | fastapi | flask | nestjs | express
src: ./examples/spring-boot-demo/src/main/java
spec: ./examples/spring-boot-demo/openapi.yaml
format: text
fail_on: breaking
rules:
  ignore_paths:
    - /internal/**
  ignore_endpoints:
    - "DELETE /social/report/legacy"
  ignore_fields:
    - "*.traceId"
  ignore_zombies: false
  severity_overrides:
    type_changed: warning
```

**优先级**：CLI 显式 flag > 配置文件 > 内置默认值。相对路径 `src` / `spec` 以配置文件所在目录为基准解析。

## 适用场景与边界

- **最适合的场景**：
  - 接口文档在 **Apifox** 或独立 OpenAPI 仓库中维护（契约优先 / 前后端协作），需要避免“代码改了、文档忘了改”；
  - 希望在 PR / CI 阶段**无需启动微服务、MySQL、Redis**，毫秒级拦截破坏性 API 变更（Breaking Change）；
  - 希望让 AI 编程工具（Cursor / Claude / Codex）通过 MCP 自动检查并安全增量回写文档。
- **已知边界（与互补工具）**：
  - **静态分析 vs 运行时测试**：DocSync 仅做静态源码解析，不会执行运行期拦截器、全局异常包装（如 `@RestControllerAdvice`）或自定义 Jackson 运行期序列化逻辑；如需验证真实运行期 HTTP 响应，建议与 **Schemathesis** 等运行时契约测试工具搭配使用。
  - **代码即文档团队**：若团队文档完全由 `springdoc` / `swag` / FastAPI 在运行期自动生成且无需与外部文档平台同步，DocSync 的日常同步价值较小，仅在需要“零启动 CI Breaking Change 门禁”时有帮助。

## 配套 JetBrains 全家桶插件

> 配套的 **DocSync for JetBrains** 插件（兼容 IntelliJ IDEA / GoLand / PyCharm / WebStorm 2024.1+）已独立开源在 **[tangchengxiang666/DocSync-JetBrains](https://github.com/tangchengxiang666/DocSync-JetBrains)**，可直接前往 [Releases](https://github.com/tangchengxiang666/DocSync-JetBrains/releases) 下载 `.zip` 安装包（`Settings → Plugins → ⚙️ → Install Plugin from Disk...`）。

插件将 CLI 能力直接融入 IDE：

- **多语言行号 Gutter 图标**：支持 Spring Boot (`.java`)、Gin (`.go`)、FastAPI (`.py`)、NestJS (`.ts`)，点击行号旁图标即可一键同步、预览补丁或检测漂移
- **底部可视化接口比对面板**：支持按多模块映射分组扫描与批量同步、扫描/同步前自动落盘保存、可选「说明变更检测」开关与右键忽略规则
- **秒级源码跳转**：双击接口直达方法声明，Spring 项目支持双击字段穿透泛型（如 `CommonResult<PageResult<T>>`）直达 DTO/VO 字段定义

## MCP 配置示例

在 Cursor / Claude Desktop / Codex 的 MCP 配置中加入：

```json
{
  "mcpServers": {
    "docsync": {
      "command": "docsync",
      "args": ["mcp"],
      "env": {
        "APIFOX_ACCESS_TOKEN": "APS-xxxxxxxx"
      }
    }
  }
}
```

暴露的 3 个 MCP 工具：`check_api_drift`、`generate_openapi_patch`、`sync_to_apifox`（`dry_run` 默认为 `true`）。

## GitHub Action

```yaml
name: API DocSync Check
on: [pull_request]

jobs:
  docsync:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: tangchengxiang666/DocSync/action@v0.5.0
        with:
          src: ./src/main/java
          spec: ./openapi.yaml
          git-diff: origin/${{ github.base_ref }}
          fail-on: breaking
```

`action/action.yml` 优先自动下载 Release 预编译二进制（秒级启动），支持 `spec-url`、`apifox-project`、`apifox-token`、`git-diff`、`lang`、`config`、`version` 等可选输入。

## 架构

```text
cmd/docsync          CLI (cobra) + init / check / patch / ui / mcp 子命令
internal/parser      多语言并发静态解析（Spring Boot + AST 缓存 / Gin / FastAPI / NestJS）→ IR
internal/config      .docsyncrc.yaml 加载与校验
internal/diff        IR 对比引擎（含 CompareScoped / 全局请求头识别）与规则过滤
internal/adapter     OpenAPI / URL / Apifox（含短期缓存与自动失效）→ IR
internal/patch       增量 OpenAPI 3.0.3 补丁（4 层字段说明提取 + components.schemas $ref 复用）
internal/tui         Bubble Tea 交互式终端界面（docsync ui）
internal/i18n        自动系统语言探测与中英双语本地化
internal/progress    TTY 进度条
internal/gitdiff     安全 git 变更文件枚举
internal/mcp         纯 Go stdio MCP Server
internal/reporter    text / markdown / json 报告
internal/ir          统一契约中间模型
```

## 许可

[MIT](./LICENSE)（示例代码仅用于演示漂移场景）
