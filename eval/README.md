# DocSync Accuracy Benchmark (`eval/`)

本目录的准确度评测集包含 **9 个套件、82 个路由、30 条预期漂移**，用于验证各解析器与 Diff 引擎的精确率、召回率和 F1。一个路由可以同时存在类型和必填性等多条漂移。Express 套件中的 `GET /catalog/products` 返回数组，Swagger 2.0 声明为对象，计为一条响应类型漂移。DRF 订单示例的文档只写了响应描述，缺少列表、创建、详情、完整更新和局部更新这 5 个操作的响应结构。删除操作返回 204，无需响应体。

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
| **Django REST Framework** | 9 | 路由注册、视图集、序列化器的默认必填性、允许空值和局部更新 |
| **ASP.NET Core** | 7 | 控制器路由、路径约束、查询参数、请求体和响应 DTO |

此外，`TestStaticAnalysisBoundaries` 专门记录静态分析的已知边界（如运行期 `for` 循环动态注册路由），明确区分“应覆盖”与“静态分析物理边界”。

## 运行方式

```bash
go test -v ./eval/...
```

另有一组[框架行为回归测试](../internal/runner/runtime_contract_test.go)，覆盖 8 个框架的 50 个操作，包括 DRF 普通序列化器、自定义动作和 Gin 重定向。测试分别用全量扫描、源码相对路径和绝对路径进行导出，并核对接口集合、参数、关键字段和响应码。这些期望来自框架路由表、请求实测或原生 API 描述，CI 使用固定样例，无需启动框架。更新期望时应重新验证框架行为，避免直接复制 DocSync 的导出结果。

```bash
go test -count=1 -run 'TestRuntimeContracts|TestDRFPartialUpdate' ./internal/runner
```

## 路由与类型解析回归

下面的用例单独运行，不计入上表的 82 个路由。

- [Express 路由和请求体](../internal/parser/express/arrays_test.go) 检查字符串路径数组、路由挂载和链式注册。嵌套解构按原始 JSON 字段名合并，空对象默认值保留为对象。计算表达式和正则路径不展开。
- [NestJS 启动配置](../internal/parser/nestjs/bootstrap_test.go) 检查全局前缀、排除项和 URI 版本。解析器按最近的应用入口目录关联控制器，依次拼接全局前缀、版本段和路由。方法版本优先于控制器版本，未指定版本时使用应用默认值。`VERSION_NEUTRAL` 不添加版本段。
- [NestJS 模块路由](../internal/parser/nestjs/modules_test.go) 检查 `RouterModule.register`、跨文件路由表、嵌套 `children` 和共享控制器。模块路径放在 URI 版本段之后、控制器路径之前。只导入其他模块不会给它的控制器附加前缀。
- [FastAPI 模型绑定](../internal/parser/fastapi/aliases_test.go) 检查 Pydantic 内置别名生成器、字段别名和继承。输入与输出字段名不同时，分别生成组件和对应的父级引用。`Depends()` 使用模型构造参数，保留可静态确定的标量默认值与必填性。解析器不会执行自定义生成器或默认值工厂。
- [ASP.NET Core 的 JSON 命名](../internal/parser/aspnet/json_test.go) 检查 MVC 默认的 camelCase、`JsonPropertyName` 别名和显式关闭命名策略的配置。查询参数、表单字段和字典键不套用 JSON 属性命名规则。
- [NestJS 类型用例](../internal/parser/nestjs/type_resolution_test.go) 对内联对象、别名、泛型、字典和联合类型执行源码解析、OpenAPI 导出与回读，并检查跨文件增量扫描。TypeScript 对象联合允许一个值同时匹配多个分支，因此使用 `anyOf`。查询参数展开时，只有每个分支都要求的字段才标记为必填。
- [跨框架类型用例](type_shapes_test.go) 检查 FastAPI、Gin 和 Spring 的字典值类型，以及 Express 嵌套响应和解构参数。字典值漂移在报告中用 `.*` 表示，例如 `requestBody.counts.*`。
- NestJS 枚举用例覆盖字符串值、整数自增、负数、别名和跨文件引用。映射类型覆盖字面量键、`keyof`、`T[K]` 和可选性修饰符。OpenAPI 3.0 的数组只能使用一个 `items` 模式，元组用 `minItems`、`maxItems` 和元素类型的 `anyOf` 表达长度及取值范围，无法约束各位置的类型顺序。
- [Spring 嵌套类型用例](../internal/parser/springboot/nested_types_test.go) 检查 Java 内部类、Kotlin 嵌套类、跨包同名类型和增量扫描。导出已登记的 Spring 组件时，循环引用会指回对应的 `$ref`。无法解析的递归分支保留对象占位。
- [补丁回归](../internal/patch/apply_test.go) 同时验证 JSON 和 YAML。纯字典的旧必填键会被检出并清理，显式声明的手写属性及其必填性会保留。[Express 解构用例](../internal/parser/express/parser_test.go) 检查请求体的字面量默认值，查询参数仍按字符串处理。
- 静态解析支持常见的相对路径导入和具名转导出，无法完整执行 TypeScript 编译器的条件类型推导或运行期计算表达式。

```bash
go test -count=1 ./internal/parser/nestjs ./internal/parser/fastapi ./internal/parser/springboot ./internal/parser/express ./internal/parser/aspnet ./internal/diff ./internal/patch ./eval
go test -run '^$' -fuzz '^FuzzTypeExpression$' -fuzztime=15s ./internal/parser/nestjs
```

CI 会自动执行该评测集，并要求路由识别与漂移检测的 F1 均不低于 **0.95**。
