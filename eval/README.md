# DocSync Accuracy Benchmark (`eval/`)

本目录包含 DocSync 跨语言、跨规范版本的自动化准确度评测集，用于量化验证各解析器与 Diff 引擎的 **Precision（精确率）/ Recall（召回率）/ F1**。

## 评测覆盖范围

- **Spring Boot (Java)**：自定义元注解展开（`@AdminApi`）、跨类静态常量路由、`@JsonProperty` 别名、`@JsonIgnore` 过滤
- **Spring Boot (Kotlin)**：`data class`、路径参数、表达式函数与 OpenAPI 3.1
- **Gin (Go AST)**：路由分组、Struct Tag 与类型漂移
- **FastAPI (Python)**：Pydantic 模型与 OpenAPI 3.1 `type: ["integer", "null"]`
- **Flask (Python)**：`Blueprint(url_prefix=...)` 与 `<int:id>` 路径转换器
- **Express (JS/TS)**：跨文件 `app.use` 路由挂载与 Swagger 2.0 规范

## 运行方式

```bash
go test -v ./eval/...
```

CI 会自动执行该评测集，并要求路由识别与漂移检测的 F1 均不低于 **0.95**。
