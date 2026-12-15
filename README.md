# DocSync

DocSync 是面向多语言 Web 框架与 OpenAPI 3.0 的 **API 文档与代码一致性** 静态检测 CLI（v0.3）。它在 CI 或本地对比控制器/DTO 与规格说明，支持增量 git diff 扫描、OpenAPI 补丁生成、Apifox 同步、MCP Server 与 `.docsyncrc.yaml` 规则过滤。

## 核心能力

- 纯 Go、零 CGO：**Spring Boot** / **Gin** / **FastAPI** / **NestJS** 声明级静态解析，`--lang auto` 自动探测
- 本地 / URL / Apifox 项目导出加载 OpenAPI 3.0（JSON / YAML）
- 端点按 `Method + 路径模板` 匹配，递归对比请求体与 200 响应字段
- **增量模式**：`--git-diff` / `--git-staged` 仅扫描受影响 Controller
- **`patch`**：生成 OpenAPI 3.0.3 增量补丁（仅含漂移端点）
- **`mcp`**：stdio MCP Server，供 Cursor / Claude / Codex 调用
- 输出 **text / markdown / json**，可配置 `--fail-on` 控制退出码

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
docsync check  --src <目录> (--spec | --spec-url | --apifox-project) [选项]
docsync patch  --src <目录> (--spec | --spec-url | --apifox-project) [选项]
docsync mcp    # 启动 MCP Server（stdio）
```

### check / patch 共用参数

| 参数 | 说明 |
|------|------|
| `--src` | 源码根目录（可在 `.docsyncrc.yaml` 中配置） |
| `--lang` | 解析器：`auto`（默认）、`spring-boot`、`gin`、`fastapi`、`nestjs` |
| `--config` | 显式指定 `.docsyncrc.yaml`（默认从当前目录向上发现） |
| `--spec` | 本地 OpenAPI 文件（与 `--spec-url` / `--apifox-project` 三选一） |
| `--spec-url` | 远程 OpenAPI URL（http/https） |
| `--spec-header` | 拉取 URL 时附加 Header（`Key:Value`，可重复） |
| `--apifox-project` | Apifox 项目 ID |
| `--apifox-token` | Apifox Token（或环境变量 `APIFOX_ACCESS_TOKEN`） |
| `--apifox-base-url` | Apifox API 基址（默认 `https://api.apifox.com`） |
| `--git-diff` | 与指定 git ref 对比的增量扫描 |
| `--git-staged` | 仅扫描暂存区变更 |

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
# 对比（从 Apifox 导出 OpenAPI）
./docsync check --src ./src/main/java --apifox-project YOUR_PROJECT_ID

# 生成增量补丁并预览导入（不写入）
./docsync patch --src ./src/main/java --spec ./openapi.yaml --sync-apifox \
  --apifox-project YOUR_PROJECT_ID --dry-run
```

## 增量 git diff

```bash
./docsync check --src ./src/main/java --spec ./openapi.yaml --git-diff origin/main
./docsync check --src ./src/main/java --spec ./openapi.yaml --git-staged
```

## `.docsyncrc.yaml`

在项目根放置配置文件后，可直接运行 `docsync check`（无需重复传入 `--src` / `--spec`）：

```yaml
parser: spring-boot   # auto | spring-boot | gin | fastapi | nestjs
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

## MCP 配置示例

在 Cursor / Claude Desktop / Codex 的 MCP 配置中加入：

```json
{
  "mcpServers": {
    "docsync": {
      "command": "docsync",
      "args": ["mcp"]
    }
  }
}
```

或指定二进制绝对路径。工具：`check_api_drift`、`generate_openapi_patch`、`sync_to_apifox`（`dry_run` 默认为 `true`）。

## 架构

```text
cmd/docsync          CLI (cobra) + mcp 子命令
internal/parser      多语言解析（Spring Boot / Gin / FastAPI / NestJS）→ IR
internal/config      .docsyncrc.yaml 加载与校验
internal/diff        IR 对比引擎（含 CompareScoped）与规则过滤
internal/adapter     OpenAPI / URL / Apifox → IR
internal/patch       增量 OpenAPI 3.0.3 补丁
internal/gitdiff     安全 git 变更文件枚举
internal/mcp         stdio MCP Server
internal/reporter    text / markdown / json 报告
internal/ir          统一契约中间模型
```

## GitHub Action

仓库内 `action/action.yml` 支持 `spec-url`、`apifox-project`、`apifox-token`、`git-diff` 等可选输入，经 `env:` 传入 CLI。

## 许可

MIT（示例代码仅用于演示漂移场景）