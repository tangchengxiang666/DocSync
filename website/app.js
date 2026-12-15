(function () {
  const I18N = {
    zh: {
      "nav.features": "核心能力",
      "nav.frameworks": "多语言支持",
      "nav.install": "快速安装",
      "nav.integrations": "MCP & CI",
      "nav.compare": "方案对比",
      "theme.light": "浅色模式",
      "theme.dark": "深色模式",
      "theme.system": "跟随系统",
      "hero.badge": "零启动静态扫描 · Pure Go · Zero CGO",
      "hero.title": "让 API 代码与文档<br /><span class=\"gradient-text\">永远保持一致</span>",
      "hero.desc": "无需启动服务、无需入侵业务代码。静态解析 Spring Boot / Gin / FastAPI / NestJS 源码，实时检测与 OpenAPI / Swagger / Apifox 文档的每一处漂移，支持 CI 门禁拦截与 AI Agent (MCP) 一键同步。",
      "hero.ctaInstall": "一行命令安装",
      "hero.ctaGithub": "查看 GitHub 源码",
      "hero.m1": "主流后端框架",
      "hero.m2": "应用启动成本",
      "hero.m3": "内置 MCP 工具",
      "hero.m4": "跨平台零依赖分发",
      "features.eyebrow": "CORE CAPABILITIES",
      "features.title": "专为前后端高效协作打造的四大核心能力",
      "features.subtitle": "从本地开发、PR 代码审查到 AI 辅助编程，全链路守护接口契约一致性。",
      "features.c1.title": "零启动多语言静态解析",
      "features.c1.desc": "基于纯 Go 声明级 AST 静态解析源码，无需编译或启动后端服务。自动提取路由、参数、DTO 嵌套结构、泛型与校验规则。",
      "features.c2.title": "结构化 Diff 与三级告警",
      "features.c2.desc": "精准分级 BREAKING（破坏性变更）、WARNING（非破坏性漂移）与 ZOMBIE（文档僵尸接口），配合 --fail-on 成为可靠 CI 门禁。",
      "features.c3.title": "增量 git diff + DTO 反向追踪",
      "features.c3.desc": "PR 阶段仅扫描本次改动涉及的接口；即使只修改了深层嵌套的 DTO/VO，也能通过类型依赖图自动追踪到所有受影响的 Controller。",
      "features.c4.title": "增量补丁与 MCP 一键同步",
      "features.c4.desc": "仅针对变动端点生成 OpenAPI 3.0.3 补丁并安全回写 Apifox（绝不覆盖未改动接口），原生支持 Cursor / Claude / Codex MCP 调用。",
      "fw.eyebrow": "MULTI-LANGUAGE PARSERS",
      "fw.title": "一套工具，覆盖主流后端技术栈",
      "fw.subtitle": "默认 --lang auto 自动识别项目框架，也支持显式指定解析器与 .docsyncrc.yaml 自定义忽略规则。",
      "install.eyebrow": "ZERO-SOURCE INSTALLATION",
      "install.title": "无需下载源码，一行命令即刻上手",
      "install.subtitle": "支持 Windows / macOS / Linux 预编译单二进制、Go Install 与轻量 Docker 镜像。",
      "install.verifyLabel": "安装完成后验证版本：",
      "install.releases": "前往 GitHub Releases 手动下载 →",
      "int.eyebrow": "AI & CI WORKFLOWS",
      "int.title": "无缝融入 AI 编程与 GitHub Actions",
      "int.subtitle": "写完代码让 AI 自动补齐文档，提交 PR 自动拦截破坏性接口变更。",
      "int.mcpTitle": "MCP Server（Cursor / Claude / Codex）",
      "int.mcpSub": "暴露 check_api_drift、generate_openapi_patch、sync_to_apifox",
      "int.ciTitle": "GitHub Action（PR 增量卡点）",
      "int.ciSub": "秒级拉取预编译二进制，自动输出 Markdown 报告到 Summary",
      "cmp.eyebrow": "WHY DOCSYNC",
      "cmp.title": "为什么选择 DocSync？",
      "cmp.h1": "对比维度",
      "cmp.h3": "SpringDoc / Swagger 运行时",
      "cmp.h4": "普通 OpenAPI Diff 工具",
      "cmp.r1.k": "无需启动应用",
      "cmp.r1.d": "✓ 纯静态秒级扫描",
      "cmp.r1.s": "✗ 需完整启动服务与依赖",
      "cmp.r1.o": "✓ 仅对比文档文件",
      "cmp.r2.k": "直接对比「源码 vs 文档」",
      "cmp.r2.d": "✓ 真实源码即唯一事实源",
      "cmp.r2.s": "△ 依赖代码内大量注解",
      "cmp.r2.o": "✗ 只能对比文档 vs 文档",
      "cmp.r3.k": "PR Breaking 拦截 & 僵尸检测",
      "cmp.r3.d": "✓ 原生分级 + 增量 git diff",
      "cmp.r3.s": "✗ 无 PR 拦截能力",
      "cmp.r3.o": "△ 无法识别代码漏改",
      "cmp.r4.k": "AI Agent (MCP) & Apifox 增量回写",
      "cmp.r4.d": "✓ 内置 MCP + 安全增量补丁",
      "cmp.r4.s": "✗ 不支持",
      "cmp.r4.o": "✗ 不支持",
      "footer.tagline": "开源免费（MIT License）· 用纯 Go 构建的 API 契约守护工具",
      "footer.docs": "文档",
      "common.copy": "复制",
      "common.copied": "已复制 ✓"
    },
    en: {
      "nav.features": "Features",
      "nav.frameworks": "Frameworks",
      "nav.install": "Install",
      "nav.integrations": "MCP & CI",
      "nav.compare": "Comparison",
      "theme.light": "Light theme",
      "theme.dark": "Dark theme",
      "theme.system": "System theme",
      "hero.badge": "Zero-Runtime Static Scan · Pure Go · Zero CGO",
      "hero.title": "Keep API Code & Specs<br /><span class=\"gradient-text\">Always in Sync</span>",
      "hero.desc": "No server startup, no intrusive runtime annotations. Statically parse Spring Boot, Gin, FastAPI, and NestJS source code to catch every drift against OpenAPI / Swagger / Apifox in CI or sync via MCP.",
      "hero.ctaInstall": "Install in One Line",
      "hero.ctaGithub": "View on GitHub",
      "hero.m1": "Backend Frameworks",
      "hero.m2": "App Startup Cost",
      "hero.m3": "Built-in MCP Tools",
      "hero.m4": "Zero-Dependency Distribution",
      "features.eyebrow": "CORE CAPABILITIES",
      "features.title": "Four Core Capabilities Built for API Teams",
      "features.subtitle": "Protect API contract consistency across local dev, PR reviews, and AI coding workflows.",
      "features.c1.title": "Zero-Runtime Multi-Language Parsing",
      "features.c1.desc": "Pure Go declarative AST static analysis without compiling or booting services. Extracts routes, params, nested DTOs, generics, and validation rules.",
      "features.c2.title": "Structured Diff & Severity Gates",
      "features.c2.desc": "Classifies BREAKING changes, WARNING drifts, and ZOMBIE doc endpoints with configurable --fail-on exit codes for rock-solid CI gates.",
      "features.c3.title": "Incremental git diff + DTO Graph",
      "features.c3.desc": "Scan only PR-touched endpoints. Even deep nested DTO/VO edits automatically trace back to every affected controller via reverse type dependencies.",
      "features.c4.title": "Incremental Patches & MCP Sync",
      "features.c4.desc": "Generate OpenAPI 3.0.3 patches for drifted endpoints only, safely sync to Apifox without touching unchanged APIs, or invoke directly from Cursor / Claude / Codex.",
      "fw.eyebrow": "MULTI-LANGUAGE PARSERS",
      "fw.title": "One Tool for Your Entire Backend Stack",
      "fw.subtitle": "Auto-detects frameworks with --lang auto and supports custom ignore rules via .docsyncrc.yaml.",
      "install.eyebrow": "ZERO-SOURCE INSTALLATION",
      "install.title": "No Source Code Needed — Install in Seconds",
      "install.subtitle": "Prebuilt single binaries for Windows / macOS / Linux, Go install, and lightweight Docker images.",
      "install.verifyLabel": "Verify installation:",
      "install.releases": "Download from GitHub Releases →",
      "int.eyebrow": "AI & CI WORKFLOWS",
      "int.title": "Built for AI Coding & GitHub Actions",
      "int.subtitle": "Let AI fix spec drifts right after editing code, and block breaking changes automatically on every PR.",
      "int.mcpTitle": "MCP Server (Cursor / Claude / Codex)",
      "int.mcpSub": "Exposes check_api_drift, generate_openapi_patch, sync_to_apifox",
      "int.ciTitle": "GitHub Action (PR Incremental Gate)",
      "int.ciSub": "Downloads prebuilt release binary in seconds and posts Markdown summary",
      "cmp.eyebrow": "WHY DOCSYNC",
      "cmp.title": "How DocSync Compares",
      "cmp.h1": "Capability",
      "cmp.h3": "SpringDoc / Runtime Swagger",
      "cmp.h4": "OpenAPI-to-OpenAPI Diff",
      "cmp.r1.k": "Zero App Startup",
      "cmp.r1.d": "✓ Pure static scan in milliseconds",
      "cmp.r1.s": "✗ Must boot full app & dependencies",
      "cmp.r1.o": "✓ Compares spec files only",
      "cmp.r2.k": "Source Code vs Spec Diff",
      "cmp.r2.d": "✓ Source code is the source of truth",
      "cmp.r2.s": "△ Heavy runtime annotations required",
      "cmp.r2.o": "✗ Only diffs doc vs doc",
      "cmp.r3.k": "PR Breaking Gate & Zombie Detection",
      "cmp.r3.d": "✓ Built-in severities + git diff",
      "cmp.r3.s": "✗ No PR drift gating",
      "cmp.r3.o": "△ Misses unreflected code edits",
      "cmp.r4.k": "AI Agent (MCP) & Safe Apifox Sync",
      "cmp.r4.d": "✓ Native MCP + incremental patch",
      "cmp.r4.s": "✗ Not supported",
      "cmp.r4.o": "✗ Not supported",
      "footer.tagline": "Open Source (MIT License) · Pure Go API Contract Consistency Guard",
      "footer.docs": "Docs",
      "common.copy": "Copy",
      "common.copied": "Copied ✓"
    }
  };

  const TERMINAL_VIEWS = {
    text: `<span class="t-muted">DocSync Report — Checked 4 endpoints (3 drifted, 1 breaking, 1 warning, 1 zombie)</span>

<span class="t-breaking">[BREAKING]</span> POST /social/report/page
  ~ requestBody.startTime: type changed (integer -&gt; string)
  + response.200.data.list[].auditorAvatarId (missing in doc)

<span class="t-warning">[WARNING]</span>  POST /social/report/export
  + endpoint exists in code, missing in OpenAPI spec

<span class="t-zombie">[ZOMBIE]</span>   DELETE /social/report/legacy
  - endpoint exists in doc, not found in code

<span class="t-breaking">Exit code: 1</span> <span class="t-muted">(breaking changes detected)</span>`,
    markdown: `## DocSync Report

Checked **4** endpoints: **3** drifted (**1** breaking, **1** warning, **1** zombie)

| Severity | Endpoint | Drift |
|---|---|---|
| 🔴 BREAKING | \`POST /social/report/page\` | \`requestBody.startTime\`: \`integer\` → \`string\` |
| 🟡 WARNING | \`POST /social/report/export\` | endpoint exists in code, missing in OpenAPI spec |
| 🟣 ZOMBIE | \`DELETE /social/report/legacy\` | endpoint exists in doc, not found in code |`,
    json: `{
  "checkedEndpoints": 4,
  "driftedEndpoints": 3,
  "breakingCount": 1,
  "warningCount": 1,
  "zombieCount": 1,
  "endpoints": [
    {
      "method": "POST",
      "path": "/social/report/page",
      "severity": "BREAKING",
      "items": [
        { "changeType": "type_changed", "path": "requestBody.startTime" }
      ]
    }
  ]
}`
  };

  const FRAMEWORKS = {
    spring: {
      name: "Spring Boot (Java)",
      filename: "ReportController.java",
      tag: "Java",
      zh: {
        desc: "完整解析 Spring Web 注解、Java Record、泛型包装类（如 Result<PageVO<T>>）、跨包 import 与校验注解。",
        points: [
          "@RestController / @RequestMapping / @Get/Post/Put/DeleteMapping",
          "@RequestBody / @RequestParam / @PathVariable / @RequestHeader",
          "@NotNull / @NotBlank / @Schema / @JsonProperty",
          "跨文件 DTO 继承、泛型展开与循环引用安全保护"
        ]
      },
      en: {
        desc: "Statically parses Spring Web annotations, Java Records, generic wrappers (Result<PageVO<T>>), cross-package imports, and validation constraints.",
        points: [
          "@RestController / @RequestMapping / @Get/Post/Put/DeleteMapping",
          "@RequestBody / @RequestParam / @PathVariable / @RequestHeader",
          "@NotNull / @NotBlank / @Schema / @JsonProperty",
          "Cross-file DTO inheritance, generic expansion & cycle protection"
        ]
      },
      code: `@RestController
@RequestMapping("/social/report")
public class ReportController {
  @PostMapping("/page")
  public Result<PageVO<ReportVO>> page(
      @Valid @RequestBody PageQueryDTO req) {
    return Result.ok(service.page(req));
  }
}`
    },
    gin: {
      name: "Gin (Go)",
      filename: "routes.go",
      tag: "Go",
      zh: {
        desc: "直接基于 Go 官方标准库 go/ast 解析，精准识别多级链式分组路由、结构体 tag、泛型响应与 gin.H 字面量。",
        points: [
          "r.Group(\"/api\").Group(\"/v1\") 多级分组与 :id 归一化",
          "ShouldBindJSON / ShouldBindQuery + json/form/binding tag",
          "泛型 Result[T]、匿名嵌入结构体与 gin.H 字段类型推断",
          "支持内联 FuncLit 与结构体方法接收者 Handler"
        ]
      },
      en: {
        desc: "Powered directly by Go's standard go/ast library to extract chained route groups, struct tags, generic responses, and gin.H literals.",
        points: [
          "Chained r.Group(\"/api\").Group(\"/v1\") & :id normalization",
          "ShouldBindJSON / ShouldBindQuery + json/form/binding tags",
          "Generic Result[T], embedded structs & gin.H field inference",
          "Inline FuncLit & receiver method handler resolution"
        ]
      },
      code: `v1 := r.Group("/api/v1")
v1.POST("/users/:id", func(c *gin.Context) {
  var req UpdateUserReq
  if err := c.ShouldBindJSON(&req); err != nil {
    return
  }
  c.JSON(http.StatusOK, Result[UserVO]{Data: user})
})`
    },
    fastapi: {
      name: "FastAPI (Python)",
      filename: "users.py",
      tag: "Python",
      zh: {
        desc: "两阶段静态扫描 Pydantic BaseModel 继承体系、跨文件 APIRouter 挂载、多行函数签名与返回类型注解。",
        points: [
          "@app / @router 装饰器与跨文件 include_router 前缀拼接",
          "自动识别 Path / Query / Header / Body，过滤 Depends 依赖",
          "支持 Pydantic 多级继承、list[T]、Optional[T] 与 T | None",
          "同时支持 response_model= 与 -> ReturnType 返回注解"
        ]
      },
      en: {
        desc: "Two-phase static analysis for Pydantic BaseModel hierarchies, cross-file APIRouter includes, multi-line signatures, and return annotations.",
        points: [
          "@app / @router decorators & cross-file include_router prefixes",
          "Distinguishes Path / Query / Header / Body and skips Depends",
          "Multi-level Pydantic inheritance, list[T], Optional[T] & T | None",
          "Supports both response_model= and -> ReturnType annotations"
        ]
      },
      code: `router = APIRouter(prefix="/users")

@router.post("/{user_id}", response_model=list[UserOut])
async def update_user(
    user_id: int,
    payload: UpdateUserIn,
    verbose: bool = Query(False),
) -> list[UserOut]:
    ...`
    },
    nestjs: {
      name: "NestJS (TypeScript)",
      filename: "users.controller.ts",
      tag: "TypeScript",
      zh: {
        desc: "内置轻量 TypeScript 词法处理，精准解析装饰器路由、多行方法签名、嵌套泛型 Promise<Result<T>> 与 DTO 可选字段。",
        points: [
          "@Controller / @Get / @Post / @Put / @Delete / @Patch",
          "@Body / @Param / @Query（含 DTO 展开）/ @Headers",
          "自动解包 Promise<Result<UserVo>> 与 Array<T> / T[]",
          "识别 foo?: T、@IsOptional() 与 @ApiProperty({ required: false })"
        ]
      },
      en: {
        desc: "Lightweight TypeScript lexer handling decorators, multi-line methods, nested Promise<Result<T>> generics, and optional DTO fields.",
        points: [
          "@Controller / @Get / @Post / @Put / @Delete / @Patch",
          "@Body / @Param / @Query (including DTO expansion) / @Headers",
          "Unwraps Promise<Result<UserVo>> and Array<T> / T[]",
          "Detects foo?: T, @IsOptional(), and @ApiProperty({ required: false })"
        ]
      },
      code: `@Controller('users')
export class UsersController {
  @Get(':id')
  async findOne(
    @Param('id') id: string,
    @Query('detail') detail?: boolean,
  ): Promise<Result<UserVo>> {
    return this.usersService.findOne(id);
  }
}`
    }
  };

  const INSTALL_CMDS = {
    ps1: `irm https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.ps1 | iex`,
    sh: `curl -fsSL https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.sh | sh`,
    go: `go install github.com/tangchengxiang666/DocSync/cmd/docsync@latest`,
    docker: `docker run --rm -v "$PWD:/work" -w /work \\\n  ghcr.io/tangchengxiang666/docsync:latest check \\\n  --src ./src/main/java --spec ./openapi.yaml`
  };

  let currentLang = localStorage.getItem("docsync-lang") || "zh";
  let currentThemeMode = localStorage.getItem("docsync-theme") || "system";
  let currentFw = "spring";
  let currentInstall = "ps1";

  const mediaQuery = window.matchMedia("(prefers-color-scheme: dark)");

  function applyTheme(mode) {
    currentThemeMode = mode;
    localStorage.setItem("docsync-theme", mode);
    const resolved = mode === "system" ? (mediaQuery.matches ? "dark" : "light") : mode;
    document.documentElement.setAttribute("data-theme", resolved);
    document.documentElement.setAttribute("data-theme-mode", mode);
    document.querySelectorAll(".theme-opt").forEach((btn) => {
      btn.classList.toggle("active", btn.dataset.themeValue === mode);
    });
  }

  mediaQuery.addEventListener("change", () => {
    if (currentThemeMode === "system") {
      applyTheme("system");
    }
  });

  function applyLanguage(lang) {
    currentLang = lang === "en" ? "en" : "zh";
    localStorage.setItem("docsync-lang", currentLang);
    document.documentElement.setAttribute("lang", currentLang === "en" ? "en" : "zh-CN");

    const dict = I18N[currentLang];
    document.querySelectorAll("[data-i18n]").forEach((el) => {
      const key = el.getAttribute("data-i18n");
      if (dict[key] !== undefined) {
        if (key === "hero.title") {
          el.innerHTML = dict[key];
        } else {
          el.textContent = dict[key];
        }
      }
    });

    document.querySelectorAll("[data-i18n-title]").forEach((el) => {
      const key = el.getAttribute("data-i18n-title");
      if (dict[key] !== undefined) {
        el.setAttribute("title", dict[key]);
      }
    });

    const langLabel = document.getElementById("lang-label");
    if (langLabel) {
      langLabel.textContent = currentLang === "zh" ? "EN" : "中文";
    }

    renderFramework(currentFw);
  }

  function renderTerminal(kind) {
    const out = document.getElementById("term-output");
    if (out && TERMINAL_VIEWS[kind]) {
      out.innerHTML = TERMINAL_VIEWS[kind];
    }
    document.querySelectorAll(".term-tab").forEach((t) => {
      t.classList.toggle("active", t.dataset.term === kind);
    });
  }

  function renderFramework(key) {
    currentFw = key;
    const fw = FRAMEWORKS[key];
    if (!fw) return;
    const localized = fw[currentLang];
    document.getElementById("fw-name").textContent = fw.name;
    document.getElementById("fw-desc").textContent = localized.desc;
    document.getElementById("fw-filename").textContent = fw.filename;
    document.getElementById("fw-lang-tag").textContent = fw.tag;
    document.getElementById("fw-code").textContent = fw.code;

    const list = document.getElementById("fw-points");
    list.innerHTML = "";
    localized.points.forEach((pt) => {
      const li = document.createElement("li");
      li.textContent = pt;
      list.appendChild(li);
    });

    document.querySelectorAll("[data-fw]").forEach((btn) => {
      btn.classList.toggle("active", btn.dataset.fw === key);
    });
  }

  function renderInstall(key) {
    currentInstall = key;
    const el = document.getElementById("install-cmd");
    if (el && INSTALL_CMDS[key]) {
      el.textContent = INSTALL_CMDS[key];
    }
    document.querySelectorAll("[data-install]").forEach((btn) => {
      btn.classList.toggle("active", btn.dataset.install === key);
    });
  }

  // Event bindings
  document.getElementById("lang-toggle").addEventListener("click", () => {
    applyLanguage(currentLang === "zh" ? "en" : "zh");
  });

  document.querySelectorAll(".theme-opt").forEach((btn) => {
    btn.addEventListener("click", () => applyTheme(btn.dataset.themeValue));
  });

  document.querySelectorAll(".term-tab").forEach((btn) => {
    btn.addEventListener("click", () => renderTerminal(btn.dataset.term));
  });

  document.querySelectorAll("[data-fw]").forEach((btn) => {
    btn.addEventListener("click", () => renderFramework(btn.dataset.fw));
  });

  document.querySelectorAll("[data-install]").forEach((btn) => {
    btn.addEventListener("click", () => renderInstall(btn.dataset.install));
  });

  document.querySelectorAll(".copy-btn").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const target = document.getElementById(btn.dataset.copyTarget);
      if (!target) return;
      try {
        await navigator.clipboard.writeText(target.textContent);
        const orig = I18N[currentLang]["common.copy"];
        btn.textContent = I18N[currentLang]["common.copied"];
        btn.classList.add("copied");
        setTimeout(() => {
          btn.textContent = I18N[currentLang]["common.copy"] || orig;
          btn.classList.remove("copied");
        }, 1600);
      } catch {
        // Fallback for non-HTTPS origins
        const ta = document.createElement("textarea");
        ta.value = target.textContent;
        ta.style.position = "fixed";
        ta.style.opacity = "0";
        document.body.appendChild(ta);
        ta.select();
        document.execCommand("copy");
        document.body.removeChild(ta);
        btn.textContent = I18N[currentLang]["common.copied"];
        btn.classList.add("copied");
        setTimeout(() => {
          btn.textContent = I18N[currentLang]["common.copy"];
          btn.classList.remove("copied");
        }, 1600);
      }
    });
  });

  // Init
  applyTheme(currentThemeMode);
  applyLanguage(currentLang);
  renderTerminal("text");
  renderInstall(currentInstall);
})();
