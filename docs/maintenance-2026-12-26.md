# DocSync 本地巡检记录（2026-12-26）

本次检查覆盖 Go 主仓库的构建、安装、文件输出、MCP 通信和远程适配器。以下结果来自本地工作区，包含此前已在工作区的解析器修复。没有发布新版本或更新线上服务。

## 问题与处理

| 范围 | 检查结果 | 修复与复测位置 |
| --- | --- | --- |
| 安装包完整性 | 校验清单缺少对应包时，安装脚本可能继续解压。复合 Action 另行下载，跳过了校验 | `install.sh`、`install.ps1` 要求文件名精确匹配，且只有一条正确的 SHA-256。`action/action.yml` 复用脚本，预编译包不可用时从当前 Action 源码构建 |
| 构建权限 | CI 没有显式限定权限，发布和容器任务共用写权限 | `.github/workflows/` 为 CI 仅保留读取权限，发布和推送镜像各自申请所需权限。固定第三方 Action 的提交，检出后不保留凭据 |
| 远程错误信息 | 请求失败时可能打印完整 URL 或 Webhook 响应。先截断再脱敏可能留下部分凭据 | `internal/adapter/httputil/`、各远程适配器和 `internal/changelog/` 保留错误类别或 HTTP 状态，先脱敏再截断。通用适配器省略超过 8 KiB 的错误响应正文 |
| 输入文档保护 | `changelog`、`init --force` 或交互式补丁导出可能指向输入文档 | `internal/fileutil/` 统一检查输入与输出是否为同一文件，包括硬链接和符号链接。`cmd/docsync/` 和 `internal/tui/` 均有回归测试 |
| 写入异常 | `export` 在写入后才验证语言。部分报告忽略写入失败或提前截断已有文件 | 无效参数在输出前拒绝。已有普通文件先写同目录临时文件，成功后替换并保留权限位和符号链接。新文件独占创建，写入报错时清理。`check`、`diff` 输出失败返回错误码 2 |
| MCP 通信 | 整行读完后才检查 16 MiB 上限，输出短写没有上报，部分无效请求无响应 | `internal/mcp/server.go` 分段检查大小，传播序列化和写入错误，区分解析错误与无效请求。`transport_test.go` 覆盖无换行尾帧、错误后继续读取和超长输入 |
| HTTP 客户端 | 零值客户端首次使用时修改共享字段，YApi 多个 GET 调用忽略构造请求的错误 | 默认客户端改为局部变量，YApi 统一处理构造错误 |
| 构建与维护 | `go test ./...` 通过时 `go build ./...` 仍可能失败，评测用例类型仅在测试文件中定义 | 类型移至 `eval/suites.go`。CI 增加全量构建、模块校验、依赖清单和安装脚本检查。清理 13 条 Staticcheck 诊断，包括旧解析函数和废弃 API |
| 工具链和依赖 | 本地建议工具链、CI 和容器使用旧版 Go，镜像构建曾复制整个工作区 | `go.mod` 保留最低 Go 1.24.0，建议 Go 1.26.12。更新 Cobra、pflag、x/sys、x/text。`Dockerfile` 使用 Go 1.26 和 Alpine 3.24，`.dockerignore` 限定构建输入 |

## 验证记录

- Windows amd64 下 Go 1.26.12 和 Go 1.24.7 的 35 个含测试包均通过，Go 1.26.12 的竞态检测也全部通过。全量构建、Vet、Staticcheck 2026.2.2、actionlint 1.7.12 和模块校验均通过。
- 两套离线安装用例各覆盖正常、缺项、重复、哈希不符和仅文件名后缀相同五种情况。Shell 用模拟包完成安装，PowerShell 在进入解压时停止，未修改用户 PATH。
- 八个框架共 37 个接口操作，分别以 JSON 和 YAML 跑完补丁写入和再次检查。固定评测集含 82 条路由和 24 个漂移用例，两项 F1 均为 1.00，仅代表该样本集。
- 本地 Docker 镜像在断网、只读挂载示例的条件下执行四个官方示例，每个都检测到 4 个端点、1 个破坏性变更、1 个警告和 1 个僵尸接口，按设计退出 1。
- `BenchmarkRedactSecrets/repeated` 使用 100 组重复参数，运行 3 次取中位数。耗时由 674,541 ns/op 降至 7,828 ns/op，分配由约 1,444,000 B/op 降至 9,472 B/op，分配次数由 402 降至 2。该基准仅衡量脱敏函数。

## 复测命令

在仓库根目录执行。安装用例使用本地模拟数据，Shell 测试需要 `sha256sum`，PowerShell 测试应使用独立进程。

```sh
go mod verify
go mod tidy -diff
go build ./...
go vet ./...
go test -count=1 ./...
go test -count=1 -race ./...
go test -v -count=1 ./eval
go test -run '^$' -bench BenchmarkRedactSecrets -benchmem -benchtime 500ms -count 3 ./internal/adapter/httputil
staticcheck ./...
actionlint
sh scripts/test-install.sh
pwsh -NoProfile -File scripts/test-install.ps1
```

本次未执行线上探测、第三方平台真实写入或 GitHub 托管发布。SHA-256 只验证安装包与同一发布页的清单一致，不能独立证明发布者身份。依赖完整性校验、静态检查和回归测试也无法证明项目没有未知漏洞。
