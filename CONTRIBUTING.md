# Contributing to DocSync

感谢你对 **DocSync** 感兴趣！欢迎提交 Bug 报告、新框架解析器、规则增强或文档改进。

Thank you for your interest in contributing to **DocSync**! Bug reports, new framework parsers, rule enhancements, and documentation improvements are all welcome.

---

## 本地开发环境 / Development Setup

- Go `1.24+`（零 CGO 即可编译：`CGO_ENABLED=0`）
- 克隆仓库并运行全量测试：

```bash
git clone https://github.com/tangchengxiang666/DocSync.git
cd DocSync
go vet ./...
go test -v -race ./...
CGO_ENABLED=0 go build ./cmd/docsync
```

---

## 新增语言/框架解析器指南 / Adding a New Framework Parser

1. 在 `internal/parser/<framework>/` 下新建包，实现 `parser.CodeParser` 接口（推荐同时实现 `parser.IncrementalParser` 以支持 `--git-diff` 增量扫描）。
2. 将路由、参数、请求体和响应体统一转换为 `internal/ir` 中间契约模型（使用 `ir.NormalizeHTTPPath` 规范化路径）。
3. 在 `internal/parser/registry.go` 中注册解析器名称、别名以及 `Detect()` 自动探测规则。
4. 编写充分的单元测试（含嵌套 DTO、泛型/数组、循环引用防死循环、以及相对路径 `ParseChanged` 回归测试）。
5. 可在 `examples/<framework>-demo/` 补充最小可运行示例。

---

## 提交规范与 Pull Request / Commits & PRs

- 请遵循 **Conventional Commits** 规范（例如：`feat: ...`、`fix: ...`、`docs: ...`、`test: ...`、`refactor: ...`）。
- 提交 PR 前请确保：
  - `go vet ./...` 通过
  - `go test -race ./...` 通过
  - `CGO_ENABLED=0 go build ./cmd/docsync` 无报错
  - 变更逻辑附带对应的单元测试
