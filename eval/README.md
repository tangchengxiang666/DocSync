# DocSync Accuracy Benchmark (`eval/`)

本目录包含 DocSync 跨语言、跨规范版本的自动化准确度评测集（**7 大套件、66 个路由、18 处真实漂移 + 48 个无漂移对照路由**），用于量化验证各解析器与 Diff 引擎的 **Precision（精确率）/ Recall（召回率）/ F1**。

## 评测覆盖范围

| Suite | Routes | 重点覆盖场景 |
|---|---:|---|
| **Spring Boot (Java · Complex)** | 16 | 元注解展开（`@AdminApi`/`@AdminPost`）、跨类常量拼接、深层泛型 `CommonResult<PageResult<T>>`、多级继承 DTO、自引用树节点、全局 Header 免误报、`@JsonProperty`/`@JSONField`、`@JsonIgnore`/`transient`、`enum`、`@RequestPart`/`MultipartFile`、僵尸接口 |
| **Spring Boot (Kotlin · OAS 3.1)** | 8 | `data class`、`enum class`、`@field:NotBlank`、`Unit`、表达式函数、OAS 3.1 可空类型数组 |
| **Gin (Go AST)** | 10 | 多级 `.Group()`、`ShouldBindJSON`、`c.Param`、Struct Tag 与缺失接口 |
| **FastAPI (Python · OAS 3.1)** | 8 | `APIRouter` + `include_router`、多级 Pydantic 继承、`Optional[T]`、OAS 3.1 `anyOf` + `type: ["...", "null"]` |
| **Flask (Python Blueprint)** | 8 | `Blueprint(url_prefix=...)`、`@bp.route`/`@bp.get`/`@bp.post`/`@bp.put`/`@bp.delete`、`<int:id>`/`<uuid:uid>` 转换器 |
| **NestJS (TypeScript)** | 8 | `@Controller`、REST 装饰器、`@Body`/`@Param`/`@Query`、`Promise<T>`/`Promise<void>` |
| **Express (JS/TS · Swagger 2.0)** | 8 | 跨文件 `app.use` 多路由挂载、`:sku` 参数、Swagger 2.0 `in: body` + `#/definitions/*` |

此外，`TestStaticAnalysisBoundaries` 专门记录静态分析的已知边界（如运行期 `for` 循环动态注册路由），明确区分“应覆盖”与“静态分析物理边界”。

## 运行方式

```bash
go test -v ./eval/...
```

CI 会自动执行该评测集，并要求路由识别与漂移检测的 F1 均不低于 **0.95**。
