# Changelog

All notable changes to **DocSync** will be documented in this file.

## [v0.8.3] - 2026-12-31

### Fixed
- FastAPI routes declaring `PlainTextResponse` or `HTMLResponse` now export string responses under `text/plain` or `text/html`. OpenAPI import, export and patch generation retain the selected media type per status code. Bodyless responses stay bodyless.
- Flask now separates request inputs, response fields and status codes for views that branch on `request.method`. Literal comparisons, membership tests and early returns keep fields from leaking between methods. Dynamic conditions retain potentially reachable branches.
- ASP.NET Core now omits unconditional `[JsonIgnore]` properties from JSON requests and responses, including nested DTOs and positional records. Conditional fields stay visible when they can appear on the wire. Query and form binding remain independent.

## [v0.8.2] - 2026-12-31

### Fixed
- FastAPI exports Pydantic `@computed_field` properties as read-only response fields and keeps `Field(exclude=True)` out of responses. Input and output schemas stay separate through inheritance and nested models, including when applying patches.
- NestJS recognizes `DefaultValuePipe` and literal query defaults, including zero, false and empty strings. A required parser placed before the default still rejects missing input.
- Gin infers string values from context accessors and error messages in `gin.H`, including local assignments. Redirects preserve the declared 3xx response without adding a JSON body or a spurious 200.
- Django REST Framework exports ordinary serializers on standard CRUD handlers, including array responses for lists, 201 for creates and 204 for deletes. Custom `@action` handlers use their own request access, serializers, literal responses and status codes.
- OpenAPI resolves local Path Item references, including chained `#/components/pathItems/…` references. JSON and YAML patches isolate the edited path from other users of a shared component. Missing or cyclic local Path Item references stop the operation before writing.

### Compatibility
- Specs documenting only a response description may now report missing DRF response schemas. External Path Item references and dynamic expressions are not evaluated. The accuracy benchmark covers 82 routes and 30 expected drifts, with 50 additional framework operations tested separately.

## [v0.8.1] - 2026-12-28

### Fixed
- Express expands literal path arrays in route registrations, chained routes and router mounts. Empty object defaults, renamed bindings and nested `req.body` destructuring retain their object shapes.
- NestJS combines global prefixes, URI versions, `RouterModule.register` paths and controller routes. Module trees, shared controllers, route exclusions and changes to imported route tables are covered by regression tests.
- FastAPI respects Pydantic's built-in alias generators and separate validation and serialization aliases, including nested models. Pydantic dependencies declared with `Depends()` or `Annotated` expose their constructor parameters with required flags and known scalar defaults.
- ASP.NET Core MVC uses web-default camelCase for JSON properties and respects `JsonPropertyName` and explicit MVC naming settings. Query and form bindings keep their own field names.

### Compatibility
- An existing spec using CLR property names may now show differences against the default MVC JSON contract. Dynamic route expressions, custom alias generators and default factories are not executed during static analysis.

## [v0.8.0] - 2026-12-26

### Added
- NestJS exports string and integer enums, including implicit numeric values, `const enum` declarations and imported aliases. Tuple schemas retain the possible item types and length bounds, including optional and rest elements.
- NestJS expands mapped types with literal keys, `keyof`, indexed access and optionality modifiers in request bodies, queries and responses. Incremental scans follow these type dependencies.
- Spring resolves Java inner classes and Kotlin nested DTOs, including sibling references and imports. Named Spring components can refer back to themselves through `$ref`.

### Fixed
- Spring distinguishes same-named types in different packages and enclosing classes. Existing AST caches are refreshed on the next scan.
- OpenAPI checks now detect required dictionary keys even when no `properties` block exists. JSON and YAML patches clear stale required keys on typed dictionaries while retaining explicitly documented properties and their required flags.
- Express infers JSON body fields from literal destructuring defaults, including arrays, numbers, booleans, renamed fields and nested objects. Query values remain strings.

### Compatibility
- OpenAPI 3.0 uses a single `items` schema. Tuple exports describe allowed item types and lengths without enforcing their order. Computed enum initializers and dynamic expressions may need manual review.

## [v0.7.10] - 2026-12-26

### Fixed
- NestJS resolves inline object types, type aliases, arrays, generics and mapped types in request bodies, queries and responses. Typed dictionaries use `additionalProperties`. Object unions use `anyOf` so a value may match multiple alternatives.
- NestJS follows relative imports and named re-exports for incremental scans, keeps generic instantiations separate, and scopes response decorators to the method they annotate.
- FastAPI infers list and dictionary request bodies while respecting explicit query bindings. It preserves concrete alternatives in Python unions. Gin and Spring retain nested map value types. Express parses nested literal responses and commas in quoted defaults.
- OpenAPI reads preserve request body requiredness. Drift checks compare typed dictionary values, including query parameters, and distinguish mixed unions from unknown types. JSON and YAML patches remove stale shape constraints when replacing schemas.

### Validation and limits
- The accuracy benchmark covers 82 routes and 25 expected drifts in nine suites. The additional case catches an Express array response documented as an object. New regression tests cover type resolution, incremental scans and OpenAPI round trips.
- Recursive types stop at an object placeholder. TypeScript conditional types and dynamically computed expressions may require manual review.

## [v0.7.9] - 2026-12-26

### Fixed
- Flask exports form fields, lists, multipart files, headers and cookies. Express recognizes header reads through `req.headers`, `req.header()` and `req.get()` without creating routes for those reads.
- Improved route and response handling across eight parsers, including explicit HEAD and OPTIONS operations, stacked FastAPI decorators, nested Spring query fields and DRF partial updates. OpenAPI imports preserve each documented 2xx status, including bodyless responses.
- CLI and TUI output checks guard against overwriting input documents. Existing files are replaced after successful rendering. Failed report writes surface as errors.
- MCP checks the 16 MiB message limit while reading, reports invalid requests and propagates output failures.

### Security and maintenance
- Installers require a unique matching SHA-256 entry before extraction. The GitHub Action uses the same verification path and can build from source when a verified archive is unavailable.
- Remote diagnostics omit credential-bearing request URLs and webhook response bodies. Error messages are redacted before truncation.
- Updated the build toolchain and dependencies, scoped workflow permissions, pinned Actions and added all-package builds and offline installer checks to CI.
- The accuracy suite now covers 82 routes and 24 drift cases in nine suites. Separate regression fixtures check 37 operations across eight frameworks.

## [v0.7.8] - 2026-12-26

### Fixed
- **Django / DRF** keeps complex non-capturing routes, expands finite repetitions, character classes and optional characters, and unescapes slashes. Nested serializers work with `many=True` and `ListSerializer(child=...)`. Request and response schemas exclude `HiddenField`.
- **FastAPI** follows callable dependency instances through `__call__` and exports query/cookie API keys, HTTP bearer and literal OAuth2 flows and scopes. Patch application checks for conflicting shared schemes.
- **Spring Boot** infers unannotated simple inputs and DELETE model attributes, unwraps optional upload parts, emits optional matrix path variants, and reads explicit `ResponseEntity` results. The AST cache is invalidated on upgrade.
- **ASP.NET Core** interprets enum values by binding source and converter, distinguishes inferred body collections from query parameters, and preserves Created, Accepted and NoContent results.
- **NestJS** handles defaulted query parameters and single/multiple file interceptors, including fields in the same multipart request. POST defaults to 201 unless overridden.
- **Gin, Flask and Express** recognize header struct bindings, list-valued query access, Flask response tuple status codes, and literal bracket access on `req.query`.

### Validation and limits
- Eight framework fixtures cover 59 operations in the regression suite, including JSON/YAML patch round trips.
- Django regex expansion is bounded at 64 variants. Inexact routes carry `x-docsync-approximate-route` and a CLI diagnostic. Check the source location before syncing. Existing documented names are retained for synthetic placeholders.

## [v0.7.7] - 2026-12-26

### Fixed
- **Django** expands optional captures and literal alternatives in `re_path`. Repetition uses representative paths (zero and one occurrence for `*`, one for `+`). OpenAPI round trips preserve empty segments left by optional captures.
- **Django REST Framework** recognizes `ListSerializer` fields, nested `DictField` values and arrays of choices declared with `MultipleChoiceField`.
- **FastAPI** resolves constructor parameters for class dependencies and exports `Security(APIKeyHeader(...))` through OpenAPI security schemes and operation requirements. Local JSON and YAML patches reject conflicting shared scheme definitions.
- **Spring MVC** binds implicit PUT and PATCH model attributes, handles `@MatrixVariable` and exports `@ResponseStatus`. File uploads infer multipart fields even without `consumes` and respect documented query bindings for `@RequestParam`.
- **ASP.NET Core** infers simple query parameters on API controllers without duplicating route parameters and retains explicit `StatusCode(...)` results.
- **Express** skips single-argument getters such as `req.get('X-Token')` when looking for routes.
- **Gin** reads file and form accessors, cookies, query arrays and maps, and binding calls including `Bind` and `ShouldBindWith`.
- **NestJS** preserves explicit `@HttpCode` responses, including bodyless 204 responses.

## [v0.7.6] - 2026-12-26

### Fixed
- **Flask** preserves quoted arguments in URL converters and filters `MethodView` handlers by the declared methods, respecting registration overrides.
- **Django REST Framework** exports `ListField` as an array with a schema inferred from its child field. **Django** expands optional literal `re_path` segments into concrete route variants.
- **Spring MVC** unwraps optional request parameters, exports `@CookieValue`, binds implicit POST model attributes as form data and includes ordinary request parameters in explicitly declared multipart bodies.
- **NestJS** combines DTOs derived with `IntersectionType`, including nested mapped types and incremental scans of either base.
- **FastAPI** follows statically referenced `Depends` functions across modules and preserves explicit route status codes, including responses without a body.
- **ASP.NET Core** exports `[FromForm]` and file uploads as form or multipart request bodies, honors `[FromHeader]` aliases and preserves array element types in query parameters.
- **Express** exports `app.all` and `router.all` as the eight OpenAPI operations. Explicit method handlers take precedence and drift patches remain scoped to documented methods.

## [v0.7.5] - 2026-12-26

### Fixed
- **FastAPI** generates URL-encoded form bodies for `Form()` and multipart bodies with binary file schemas for `File()` and `UploadFile`, including arrays and mixed form fields.
- **FastAPI** binds cookies and headers to the correct locations. Header names honor explicit aliases and `convert_underscores=False`. Parameter defaults determine requiredness independently of nullability.
- **Django REST Framework** resolves the HTTP handlers of concrete generic views, including inherited handlers, overrides and literal `http_method_names` filters. Mixins alone do not create endpoints.
- **Django REST Framework** separates serializer input and output fields. Explicit `read_only` fields stay out of requests and `write_only` fields stay out of responses.
- **Django** maps unnamed `re_path` captures to positional view arguments where available and uses stable `arg1`, `arg2` names otherwise.
- **Flask** normalizes parameterized URL converters including `string(length=2)`, `any(a, b)` and `int(min=1)`.
- **Spring MVC** expands GET model attributes and implicit POJOs into query fields and distinguishes form, multipart and JSON bindings.
- **NestJS** resolves `PartialType`, `PickType` and `OmitType`, including nested calls with literal field lists and incremental scans of base DTOs.
- **NestJS** collects named `@Body('field')` selectors into an object and emits `@Query()` DTO fields in deterministic order.
- **ASP.NET Core** substitutes `[action]` and resolves action routes beginning with `~/` or `/` independently of controller prefixes.

## [v0.7.4] - 2026-12-26

### Fixed
- **FastAPI** wraps `Body(embed=True)` inputs by parameter name or alias for both `Annotated` and default-value declarations.
- **FastAPI** combines multiple body parameters into one object and preserves field and request body requiredness, including optional bodies in generated patches.
- **FastAPI** expands Pydantic `Query()` models into separate parameters with their field names, aliases and defaults.
- **ASP.NET Core** expands optional route segments, normalizes single and double catch-all parameters and preserves regex constraints containing escaped braces such as `{{3}}`.
- **Spring Boot** maps `{*path}` to the OpenAPI parameter `{path}`.
- **Express and NestJS** no longer invent a parent endpoint for `/docs/{*path}`. Express 4 anonymous `/*` segments receive collision-safe names starting at `splat`.
- **NestJS** includes DTO fields with TypeScript definite assignment assertions such as `name!: string`.

## [v0.7.3] - 2026-12-25

### Fixed
- **FastAPI** strips Starlette converter suffixes such as `{file_path:path}` from OpenAPI paths and recognizes the corresponding required path parameters, including router prefixes.
- **FastAPI** resolves `Annotated[Item, Body()]` and annotated lists to their underlying request schemas, including during incremental DTO scans.
- **Express** follows multiple router arguments and arrays in `use(prefix, ...)` even when middleware precedes them.
- **Express** shares NestJS path normalization for optional segments, regex parameters and named wildcards. Explicit routes take precedence over inferred shorter variants.
- **Spring Boot** removes inline constraints from path parameter names and preserves regex patterns on string parameters.
- **Django REST Framework** applies literal `http_method_names` lists and tuples to ViewSet actions, including inherited and custom actions.
- **Documentation** corrects the v0.6.0 changelog entry for `patch --mark-zombies-deprecated`.

## [v0.7.2] - 2026-12-24

### Fixed
- **Django REST Framework** follows custom ViewSet bases and mixins across modules, including inherited actions, overrides and `@action` routes. Detail routes use `lookup_url_kwarg`, then `lookup_field`, then `pk`.
- **NestJS** normalizes optional parameters, constrained parameters and named wildcards. Optional segments produce both route variants, with required path parameters only where present. Regular expressions are preserved as schema patterns.
- **Gin** exports `Any` for the eight HTTP operations supported by OpenAPI 3.0 and reads `Match` method lists containing string literals or `net/http` method constants, including on route groups.
- **ASP.NET Core** expands explicit `[FromQuery]` DTOs and positional records into individual query parameters, respecting binding names and required attributes. Under `[ApiController]`, unannotated local complex DTOs default to the request body.
- **MCP** reports unknown tools before validating their arguments and returns `endpoints: []` for empty `diff_api_contracts` results.
- **YApi** preserves a single `[REDACTED]` marker when query tokens are masked repeatedly.

## [v0.7.1] - 2026-12-24

### Fixed
- **FastAPI** resolves cross-file `include_router(users.router, prefix=...)` calls, including module aliases and multiple mounts. Routers with the same variable name in different modules keep their own prefixes.
- **Flask** composes nested Blueprint prefixes across files and honors registration-time `url_prefix` overrides for decorators and `add_url_rule`.
- **Django REST Framework** maps plain `ViewSet` routes to implemented actions, recognizes common model mixins and literal `@action` routes, and retains the standard read-only and full model routes.
- **NestJS** emits required OpenAPI path parameters from both controller and method templates even when the handler omits `@Param`.

## [v0.7.0] - 2026-12-23

### Added
- **Multi-Platform Documentation Adapters**: full support for **Postman** (local Collection v2.1 JSON & remote UID), **YApi** (`import_data` with merge strategies), and **ApiPost** OpenAPI gateway across CLI (`check` / `patch`), TUI (`docsync ui`), MCP Server (`sync_api_docs`), and GitHub Action
- **Expanded MCP Server (10 Tools & Protocol Negotiation)**:
  - `list_api_endpoints` searches local routes by keyword and HTTP method with pagination. `get_api_detail` returns source locations, inline schemas and generated request and response examples. Both tools are read-only and operate offline.
  - Four read-only MCP tools for source-only OpenAPI export (`export_openapi`), Git and directory comparisons (`diff_api_contracts`), changelogs (`generate_api_changelog`) and offline configuration diagnostics (`inspect_project`). MCP 2025-06-18 clients receive structured results alongside text.
  - Upgraded MCP protocol version negotiation and inline standard tool behavior annotations (`readOnlyHint`, `destructiveHint`, `idempotentHint`, `openWorldHint`)

### Fixed
- Guarded against unintended writes to Swagger 2.0 specs during `patch --apply`, cleaned up stale `required` fields, and improved unquoted `swagger: 2.0` compatibility
- Improved static route and schema parsing across frameworks: Express `app.all`/`router.all`, `app.route`/`router.route`, nested mounts; Flask `add_url_rule()` and `MethodView`; Django `re_path()` named groups and `include()` prefixes; NestJS object/array `@Controller` paths; FastAPI `Field(...)` requiredness; Spring fully-qualified annotations; ASP.NET positional `record` types; and Postman incremental sync

## [v0.6.0] - 2026-12-23

### Added
- **Source-to-Source Cross-Version Diff (`docsync diff`)**: compare API contracts directly between two source trees or Git refs (`--base <ref> --head <ref>`) with terminal, JSON, and Markdown outputs plus CI breaking-change exit codes
- **Spec-Free OpenAPI Export (`docsync export`)**: generate a clean OpenAPI 3.0.3 JSON/YAML specification directly from source code without an existing doc baseline
- **In-Place Spec Merge & Zombie Deprecation (`docsync patch`)**:
  - `--apply` to merge generated minimal patches directly back into local OpenAPI JSON/YAML files without overwriting untouched endpoints
  - `--mark-zombies-deprecated` to mark zombie endpoints as `deprecated: true` instead of deleting them
- **Changelog Generation & Notifications (`docsync changelog`)**: generate structured release changelogs from API drift and push notifications to DingTalk, Feishu, WeCom, Slack, or generic webhooks
- **Expanded Framework Support (8 Frameworks)**: added static parsers for **Django** (Python) and **ASP.NET Core** (C#), alongside Spring Boot (Java/Kotlin), Gin, FastAPI, Flask, NestJS, and Express
- **Unified Ignore & Single-File Filtering**: added unified `--ignore-file` (`.docsyncignore`) support across commands and single-side `--file` filtering

### Fixed
- Validate OpenAPI/Swagger version identifiers explicitly when loading specifications
- Return proper exit code and clear diagnostics when `patch --endpoints` matches no drifted endpoints or `--file` points to a directory

## [v0.5.1] - 2026-12-16

### Added & Fixed
- **Expanded Accuracy Benchmark (`eval/`)**: scaled from 9 routes to **66 routes across 7 suites** (Spring Boot Java/Kotlin, Gin, FastAPI, Flask, NestJS, Express) covering Swagger 2.0 / OpenAPI 3.0 / OpenAPI 3.1, deep generics, inheritance, self-referencing trees, multipart uploads, global header tolerance, and explicit static-analysis boundary tests (`TestStaticAnalysisBoundaries`)
- **NestJS `Promise<void>` Fix**: methods explicitly returning `void` / `Promise<void>` no longer emit a placeholder `200: object` response schema, eliminating false-positive `missing_in_doc:response.200` drifts
- **Flask & Express Response Extraction & No-False-Breaking Fallback**: extracts response keys from `jsonify(...)`, `return {...}`, and `res.json({...})`; falls back to opaque `any` when response shape cannot be statically inferred so documented response fields or bodyless `200` responses no longer trigger false `BREAKING` / `WARNING` drifts
- **Strict `--file` Resolution & `patch --endpoints` Warning**: `--file` now resolves paths relative to both cwd and `--src`, and returns a non-zero error when a file does not exist or matches 0 endpoints; `patch --endpoints` warns on stderr when the filter matches 0 drifted endpoints
- **Version & CLI Metadata Sync**: `docsync --version` now falls back to Go `debug.ReadBuildInfo()` for `go install ...@latest`; MCP `serverInfo.version` uses the resolved CLI version; `--lang` / `parser` docs, `init`, `action.yml`, and CI templates (`install.sh` URL) are all aligned with v0.5.1
- **Go 1.27+ Compatibility**: stripped UTF-8 BOM from `internal/parser/affected/affected.go`
- **Documentation**: added candid "When to Use & Boundaries" section to `README.md` and `README.en.md`

## [v0.5.0] - 2026-12-16

### Added
- **Swagger 2.0 & OpenAPI 3.1 Full Compatibility**:
  - Swagger 2.0: supports `basePath`, `in: body`, `in: formData` (`type: file` → `binary`), inline parameter schemas, `response.schema`, and `#/definitions/*`
  - OpenAPI 3.1: supports JSON Schema `type: ["string", "null"]`, `anyOf`/`oneOf` nullable unwrapping, and sibling `description` alongside `$ref`
- **Expanded Framework Coverage**:
  - **Spring Boot Kotlin (`.kt`)**: parses `data class`, `enum class`, use-site annotations (`@field:NotBlank`, `@field:Schema`), nullable types, and expression-body functions
  - **Express (JS/TS)**: cross-file `app.use('/prefix', router)` resolution, `:id` path params, `req.query` & `req.body` extraction
  - **Flask (Python)**: `Blueprint(url_prefix=...)`, `register_blueprint`, `@bp.route` / `@bp.post` decorators, `<int:id>` / `<uuid:uid>` converters
- **Spring Meta-Annotation Expansion & Rich Schema Extraction**:
  - Recursively expands custom composed annotations (`@interface`, e.g. `@AdminApi` wrapping `@RestController` + `@RequestMapping`)
  - Extracts Java `enum` values, `@Schema(example)`, JSR-303 constraints (`@Size`/`@Length`/`@Min`/`@Max`/`@Pattern`), `@JsonProperty`/`@JSONField(name=...)` aliases, and `@RequestPart` / `MultipartFile` (`multipart/form-data`)
- **Optional `--check-descriptions` & Apifox Controls**:
  - `--check-descriptions` / `.docsyncrc.yaml` `check_descriptions: true` to detect `@Schema(description)` and comment changes without false positives when code has no comments
  - `--target-folder-path` (`x-apifox-folder` auto-matching/creation) and `--apifox-overwrite` (`OVERWRITE_EXISTING` / `AUTO_MERGE` / `KEEP_EXISTING` / `CREATE_NEW`)
- **Accuracy Benchmark Suite (`eval/`) & CI/CD Templates**:
  - Added reproducible cross-language accuracy benchmark (`go test -v ./eval/...`) measuring Precision / Recall / F1
  - Added ready-to-copy `docs/ci/github-actions.yml` (PR drift table comments) and `docs/ci/gitlab-ci.yml`

### Fixed
- Stripped UTF-8 BOM from `internal/parser/affected/affected.go` for Go 1.27+ compatibility
- Fixed `CONST + "/{id}"` static constant route concatenation in Spring Boot parser

## [v0.4.4] - 2026-12-16

### Added & Fixed
- **Cross-Class Static Constant Route Evaluation**: resolves static `String` constants and `+` concatenations in Spring `@RequestMapping` / `@GetMapping` / `@PostMapping`
- **DTO Noise Reduction**: ignores `@JsonIgnore`, `@JSONField(serialize=false)`, and `transient` fields; treats `Void`/`void`/`?` as `any` and tolerates `null ↔ empty object`
- **Large Batch Sync (`--endpoints-file`)**: avoids Windows 32KB `CreateProcess error=206` limit when syncing hundreds of endpoints

## [v0.4.3] - 2026-12-16

### Added & Improved
- **End-to-End Performance Boost**:
  - Concurrent code parsing + remote spec loading (`runner.LoadCodeAndDoc`) across `check`, `patch`, and `ui`
  - Spring Boot parser upgraded to `filepath.WalkDir` (skipping `target`/`build`/`.git`/`node_modules`), multi-core worker pool, single-pass scanning, and persistent local `.gob` AST cache
  - Short-TTL local cache for Apifox OpenAPI exports (`--cache-ttl`, `--no-cache`, auto-invalidated on `ImportOpenAPI`)
  - Targeted `--file` flag for fast single-controller scanning and eliminated duplicate `PatchWithRules` calculation during JSON Apifox sync
- **Smart Global Header Handling**: doc-only global/auth headers (e.g. `Authorization`) are no longer falsely flagged as removed from code, and are preserved when syncing patches back to Apifox
- **IDE Navigation Metadata**: `EndpointDrift` JSON output now preserves `sourceFile` and `line` (including after `ApplyRules`) for instant IDE jump-to-source & per-module filtering

## [v0.4.2] - 2026-12-16

### Added
- **Interactive TUI Sync Progress & Target Picker**: live progress bar during Apifox sync and interactive `m` hotkey modal to adjust Apifox `moduleId` and `targetEndpointFolderId` before syncing

## [v0.4.1] - 2026-12-15

### Added
- **4-Tier Field & Endpoint Descriptions**: extracts descriptions from `@Schema` / `@Operation` / JavaDoc / line comments, preserves existing Apifox/OpenAPI descriptions, and supports MCP `field_descriptions` overrides
- **Shared `components.schemas` + `$ref` Models**: reusable DTO/VO schemas are hoisted into `components.schemas` so endpoints share data models in Apifox
- **Apifox Module & Folder Targeting + Progress Bars**: full-stack `--apifox-module` / `--target-folder` support and TTY progress bars for `check` and `ui`
- **Lean `docsync init`**: no longer auto-generates local `openapi.yaml` when none exists

## [v0.4.0] - 2026-12-15

### Added
- **Interactive Terminal UI (`docsync ui`)**: pure Go Bubble Tea + Lip Gloss TUI with split-pane endpoint explorer, `0/1/2/3` severity filtering, `/` path search, `Space`/`a` endpoint selection, `p` live OpenAPI 3.0.3 patch preview, `w` JSON export, `s` confirmed Apifox incremental sync, and `l` live EN/中文 toggle
- **Auto OS Locale Detection & `--ui-lang`**: pure Go zero-CGO language detection (Windows `GetUserDefaultUILanguage` + POSIX `LC_ALL`/`LANG`) with global `--ui-lang zh|en|auto`, `DOCSYNC_LANG`, and `.docsyncrc.yaml` `ui_lang` override
- **Enhanced `docsync init`**: full Chinese comments for `.docsyncrc.yaml`, plus automatic generation of baseline `openapi.yaml` from source code (or a commented OpenAPI 3.0.3 template when no local spec exists)

## [v0.3.1] - 2026-12-15

### Added
- **`docsync init` command**: auto-detects project source directory, backend framework (`spring-boot` / `gin` / `fastapi` / `nestjs`), and local OpenAPI files to generate a ready-to-use `.docsyncrc.yaml` (supports `--spec`, `--spec-url`, `--apifox-project`, `--output`, and `--force` overwrite guard)
- **Additional framework demos & community files**: added `examples/gin-demo`, `examples/fastapi-demo`, `examples/nestjs-demo`, `CHANGELOG.md`, `CONTRIBUTING.md`, and `.github/ISSUE_TEMPLATE`

## [v0.3.0] - 2026-12-15

### Added
- **Multi-language parser plugin registry (`--lang auto`)**:
  - **Gin (Go)** static parser powered by `go/ast` (chained `.Group()`, `ShouldBindJSON`/`ShouldBindQuery`, `reflect.StructTag`, `Result[T]`, `gin.H`, inline `FuncLit`, receiver methods, incremental `ParseChanged`)
  - **FastAPI (Python)** two-phase static parser (`APIRouter`, cross-file `include_router`, multi-line signatures & `-> ReturnType`, multi-level Pydantic `BaseModel` inheritance, `list[T]`, `Optional[T]`, `T | None`, `Depends` filtering, incremental `ParseChanged`)
  - **NestJS (TypeScript)** static parser (lightweight TS lexer, `@Controller` / `@Get/Post/Put/Delete/Patch`, `@Body`/`@Query` DTO expansion/`@Param`/`@Headers`, `Promise<Result<T>>` / `Array<T>` unwrapping, optional `?` fields, incremental `ParseChanged`)
- **`.docsyncrc.yaml` configuration & rule filtering**:
  - Upward config auto-discovery and CLI flag precedence
  - `ignore_paths` (`*` / `**`), `ignore_endpoints`, `ignore_fields` (`*.field`), `ignore_zombies`, and `severity_overrides`
- **Zero-source distribution & CI/CD**:
  - GitHub Releases cross-platform single binaries (`linux/darwin/windows × amd64/arm64`) + `checksums.txt`
  - One-line installers (`install.sh`, `install.ps1`), multi-arch Docker image (`ghcr.io/tangchengxiang666/docsync`), and prebuilt-first GitHub Action
  - Bilingual documentation (`README.md` / `README.en.md`) and demo projects for Spring Boot, Gin, FastAPI, and NestJS

## [v0.2.0] - 2026-12-15

### Added
- **Pure Go stdio MCP Server (`docsync mcp`)**: exposes `check_api_drift`, `generate_openapi_patch`, and `sync_to_apifox` (with `dry_run: true` default)
- **Remote Spec Adapters**: HTTP(S) OpenAPI/Swagger URL adapter (`--spec-url`, `--spec-header`) and Apifox Open API v1 client (`--apifox-project`, `export-openapi` & safe incremental `import-openapi`)
- **Incremental OpenAPI 3.0.3 Patch Generator (`docsync patch`)**: exports only drifted endpoints without touching unchanged or zombie routes
- **Incremental `git diff` Mode (`--git-diff`, `--git-staged`)**: reverse DTO dependency graph tracing with `CompareScoped`

## [v0.1.0] - 2026-12-15

### Added
- Initial MVP: pure Go zero-CGO Spring Boot (Java) static parser, OpenAPI 3.0 JSON/YAML loader, structured drift engine (`BREAKING` / `WARNING` / `ZOMBIE`), `text` / `markdown` / `json` reporters, Cobra CLI, GitHub Action, and `examples/spring-boot-demo`
