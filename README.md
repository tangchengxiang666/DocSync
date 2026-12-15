# DocSync

DocSync 是面向 Spring Boot 与 OpenAPI 3.0 的 **API 文档与代码一致性** 静态检测 CLI。它在 CI 或本地对比控制器/DTO 与规格说明，尽早发现契约漂移（Breaking / Warning / 僵尸接口）。

## 核心能力

- 纯 Go 实现 Spring Boot **声明级** Java 解析（零 CGO）
- 加载本地 OpenAPI 3.0（JSON / YAML），解析 `$ref`、`allOf`、嵌套 schema
- 端点按 `Method + 路径模板` 匹配，递归对比请求体与 200 响应字段
- 输出 **text / markdown / json**，可配置 `--fail-on` 控制退出码

## 10 秒体验

```bash
go build -o docsync ./cmd/docsync
./docsync check \
  --src examples/spring-boot-demo/src/main/java \
  --spec examples/spring-boot-demo/openapi.yaml \
  --format text --no-color
```

示例工程故意包含 1 处 Breaking、1 处 Warning、1 处 Zombie，以及 1 个完全一致端点。

## 命令

```text
docsync check --src <目录> --spec <openapi文件> [选项]
```

| 参数 | 默认 | 说明 |
|------|------|------|
| `--src` | （必填） | Java 源码根目录 |
| `--spec` | （必填） | OpenAPI 3.0 文件 |
| `--format` | `text` | `text` / `markdown` / `json` |
| `--fail-on` | `breaking` | `breaking` / `warning` / `none` |
| `--no-color` | `false` | 关闭终端彩色输出 |

**退出码**：`0` 未触发阈值；`1` 触发 `--fail-on`；`2` 参数或运行错误。

## 架构

```text
cmd/docsync          CLI (cobra)
internal/parser      Java Spring Boot 静态解析 → IR
internal/adapter     OpenAPI 3.0 → IR
internal/diff        IR 对比引擎
internal/reporter    text / markdown / json 报告
internal/ir          统一契约中间模型
```

## GitHub Action

仓库内 `action/action.yml` 为 Composite Action，在 Workflow 中引用后可编译运行 `docsync check`，并将 Markdown 报告写入 Job Summary。

## 许可

MIT（示例代码仅用于演示漂移场景）