# DocSync

简体中文 | [English](./README.en.md) | [官网完整文档](https://docsync.tangchengxiang.win:8443) | [JetBrains 插件](https://github.com/tangchengxiang666/DocSync-JetBrains)

[![Release](https://img.shields.io/github/v/release/tangchengxiang666/DocSync)](https://github.com/tangchengxiang666/DocSync/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/tangchengxiang666/DocSync/ci.yml?label=CI)](https://github.com/tangchengxiang666/DocSync/actions/workflows/ci.yml)
[![M8ven Score](https://m8ven.ai/badge/mcp/tangchengxiang666/docsync)](https://m8ven.ai/mcp/tangchengxiang666/docsync?s=readme)
[![JetBrains Plugin](https://img.shields.io/badge/JetBrains%20Marketplace-DocSync-000000?logo=jetbrains)](https://plugins.jetbrains.com/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](./LICENSE)

**检查后端代码与 OpenAPI / Swagger / Apifox / Postman / YApi / ApiPost 文档是否一致，并将变动接口增量同步回对应平台。**

无需启动服务，纯静态扫描控制器与 DTO/VO，自动拦截破坏性变更（字段改类型、删响应字段、新增必填参数）并生成最小增量补丁。

![DocSync 端到端演示：代码变更 -> 漂移检测 -> 增量补丁 -> 同步 Apifox](./docs/assets/demo-workflow.svg)

---

## 3 步快速上手

### 1. 安装 CLI（零源码、单文件）

```bash
# macOS / Linux
curl -fsSL https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.sh | sh
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.ps1 | iex
```

> 也支持 `go install github.com/tangchengxiang666/DocSync/cmd/docsync@latest` 或 Docker 运行，详见 [官网安装指南](https://docsync.tangchengxiang.win:8443/#docs/install)。

### 2. 检测代码与文档漂移

```bash
# 对比本地 OpenAPI / Swagger 文件
docsync check --src ./src/main/java --spec ./openapi.yaml

# 或直接对比 Apifox 项目（支持环境变量 APIFOX_ACCESS_TOKEN）
docsync check --src ./src/main/java --apifox-project 7319597
```

示例输出（发现 `BREAKING` 默认返回退出码 `1`，可直接卡住 PR / CI）：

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

### 3. 生成增量补丁并同步回文档平台

除 Apifox 外，还支持 Postman Collection（本地 v2.1 JSON 或远程 UID）、YApi（`import_data`）与 ApiPost OpenAPI 网关：

```bash
docsync patch --src ./src --postman-collection ./api.postman_collection.json --sync-postman
docsync patch --src ./src --yapi-url https://yapi.example.com --sync-yapi --yapi-merge good
docsync patch --src ./src --apipost-project YOUR_ID --sync-apipost
```

Token 请使用环境变量：`POSTMAN_API_KEY`、`YAPI_TOKEN`、`APIPOST_TOKEN`（勿写入 `.docsyncrc.yaml`）。

Postman 的 raw JSON 示例无法声明字段是否必填。DocSync 会比较字段是否存在和类型，跳过已有示例字段的必填性比较。Swagger 2.0 支持 `check` 和导出补丁，使用 `patch --apply` 前请先将文档转换为 OpenAPI 3。

### 3b. 同步回 Apifox（原有用法）

```bash
# 仅同步有漂移的接口，自动复用 components.schemas ($ref)，绝不覆盖未改动接口
docsync patch --src ./src/main/java --apifox-project 7319597 --sync-apifox
```

> 想在终端里可视化勾选同步？直接运行 `docsync ui`；想自动生成配置文件？运行 `docsync init`。

---

## 支持范围

| 维度 | 支持内容 |
|---|---|
| **后端框架** | Spring Boot (Java & Kotlin)、Gin (Go)、FastAPI (Python)、Flask (Python)、Django (Python)、NestJS (TS)、Express (JS/TS)、ASP.NET Core (C#)（`--lang auto` 自动识别） |
| **文档协议** | Swagger 2.0、OpenAPI 3.0、OpenAPI 3.1（本地文件 / 远程 URL / Apifox / Postman Collection / YApi / ApiPost / 零文档源码直对） |
| **使用形态** | CLI（`check` / `patch` / `diff` / `export` / `changelog`）、交互式 TUI（`docsync ui`）、CI/CD 门禁、MCP Server（Cursor / Claude / Codex） |
| **IDE 插件** | **[DocSync for JetBrains](https://github.com/tangchengxiang666/DocSync-JetBrains)**（支持 IDEA / GoLand / PyCharm / WebStorm / Rider 2024.1+，含 Git 提交前契约门禁、一键生成 `.http` 调试请求、行内漂移波浪线与原生左右 Diff） |

---

## 完整文档（官网）

高级用法、完整参数表与工程集成指南已整理至 **[DocSync 官网文档中心](https://docsync.tangchengxiang.win:8443)**：

- [源码跨版本对比（`docsync diff`）与零文档导出（`docsync export`）](https://docsync.tangchengxiang.win:8443/#docs/diff)
- [增量扫描（`--git-diff` / `--git-staged` / `--file`）](https://docsync.tangchengxiang.win:8443/#docs/incremental)
- [Apifox 同步、本地原位合并（`--apply`）与僵尸接口标废弃（`--mark-zombies-deprecated`）](https://docsync.tangchengxiang.win:8443/#docs/patch)
- [契约变更日志与群通知（`docsync changelog`）](https://docsync.tangchengxiang.win:8443/#docs/changelog)
- [配置文件 `.docsyncrc.yaml` 与统一 `--ignore-file` 忽略规则](https://docsync.tangchengxiang.win:8443/#docs/config)
- [GitHub Actions / GitLab CI 开箱模板](https://docsync.tangchengxiang.win:8443/#docs/ci)
- [MCP Server 接入（Cursor / Claude / Codex）](https://docsync.tangchengxiang.win:8443/#docs/mcp)
- [JetBrains 全家桶插件指南](https://docsync.tangchengxiang.win:8443/#plugin)
- [准确度评测集（`eval/` 66 路由基准）](./eval/README.md)

---

## 适用场景与边界

- **最适合**：在 **Apifox**、**Postman**、**YApi**、**ApiPost** 或独立 OpenAPI/Swagger 文件中维护接口文档的团队，以及希望在 PR / CI 阶段零启动拦截 Breaking Change 的团队。
- **静态分析边界**：无需启动服务也意味着不会执行运行期拦截器、全局异常包装（如 `@RestControllerAdvice`）或自定义序列化器；如需运行期真实响应校验，推荐与 [Schemathesis](https://github.com/schemathesis/schemathesis) 互补使用。
- **自动生成文档团队**：若文档完全由 `springdoc` / `swag` / FastAPI 运行时自动导出，日常同步价值较小，可按需用于 PR 破坏性变更门禁。

## 许可协议

[MIT](./LICENSE)
