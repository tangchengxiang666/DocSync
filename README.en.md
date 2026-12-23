# DocSync

[简体中文](./README.md) | English | [Documentation Website](https://docsync.tangchengxiang.win:8443) | [JetBrains Plugin](https://github.com/tangchengxiang666/DocSync-JetBrains)

[![Release](https://img.shields.io/github/v/release/tangchengxiang666/DocSync)](https://github.com/tangchengxiang666/DocSync/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/tangchengxiang666/DocSync/ci.yml?label=CI)](https://github.com/tangchengxiang666/DocSync/actions/workflows/ci.yml)
[![M8ven Score](https://m8ven.ai/badge/mcp/tangchengxiang666/docsync)](https://m8ven.ai/mcp/tangchengxiang666/docsync?s=readme)
[![JetBrains Plugin](https://img.shields.io/badge/JetBrains%20Marketplace-DocSync-000000?logo=jetbrains)](https://plugins.jetbrains.com/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](./LICENSE)

**Check whether your backend code matches OpenAPI / Swagger / Apifox / Postman / YApi / ApiPost specs, and sync incremental patches back to the configured platform.**

Zero-runtime static analysis — no server startup needed. Catches breaking contract drifts (type changes, removed response fields, new required params) and generates minimal incremental OpenAPI patches.

![DocSync End-to-End Workflow: Code Diff -> Drift Report -> Incremental Patch -> Apifox Sync](./docs/assets/demo-workflow.svg)

---

## 3-Step Quick Start

### 1. Install CLI (Single Binary, Zero CGO)

```bash
# macOS / Linux
curl -fsSL https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.sh | sh
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.ps1 | iex
```

> Also available via `go install github.com/tangchengxiang666/DocSync/cmd/docsync@latest` or Docker — see the [Installation Guide](https://docsync.tangchengxiang.win:8443/#docs/install).

### 2. Check Code vs. Spec Drift

```bash
# Compare against a local OpenAPI / Swagger file
docsync check --src ./src/main/java --spec ./openapi.yaml

# Or compare directly against an Apifox project (reads APIFOX_ACCESS_TOKEN)
docsync check --src ./src/main/java --apifox-project 7319597
```

Example output (exits with code `1` on `BREAKING` drifts for CI gates):

```text
DocSync Report — Checked 4 endpoints (3 drifted, 1 breaking, 1 warning, 1 zombie)

[BREAKING] POST /social/report/page
  ~ requestBody.startTime: type changed (integer -> string)
  + response.200.data.list[].auditorAvatarId (missing in doc)

[WARNING]  POST /social/report/export
  + endpoint exists in code, missing in OpenAPI spec

[ZOMBIE]   DELETE /social/report/legacy
  - endpoint exists in doc, not found in code
```

### 3. Generate Incremental Patch & Sync Back to Your Platform

In addition to Apifox, DocSync supports Postman Collection (local v2.1 JSON or remote UID), YApi (`import_data`), and ApiPost OpenAPI gateway:

```bash
docsync patch --src ./src --postman-collection ./api.postman_collection.json --sync-postman
docsync patch --src ./src --yapi-url https://yapi.example.com --sync-yapi --yapi-merge good
docsync patch --src ./src --apipost-project YOUR_ID --sync-apipost
```

Pass tokens via environment variables: `POSTMAN_API_KEY`, `YAPI_TOKEN`, `APIPOST_TOKEN` (never commit them to `.docsyncrc.yaml`).

Postman raw JSON examples cannot declare required fields. DocSync checks field presence and types, skipping requiredness comparisons for fields in the example. You can check Swagger 2.0 documents and export patches. Convert the document to OpenAPI 3 before using `patch --apply`.

### 3b. Sync Back to Apifox

```bash
# Sync only drifted endpoints with reusable components.schemas ($ref); untouched endpoints are never overwritten
docsync patch --src ./src/main/java --apifox-project 7319597 --sync-apifox
```

> Prefer an interactive terminal UI? Run `docsync ui`. Want to scaffold `.docsyncrc.yaml`? Run `docsync init`.

---

## Supported Matrix

| Dimension | Supported |
|---|---|
| **Frameworks** | Spring Boot (Java & Kotlin), Gin (Go), FastAPI (Python), Flask (Python), Django (Python), NestJS (TS), Express (JS/TS), ASP.NET Core (C#) (`--lang auto`) |
| **Spec Formats** | Swagger 2.0, OpenAPI 3.0, OpenAPI 3.1 (local file / remote URL / Apifox / Postman Collection / YApi / ApiPost / zero-spec source diff) |
| **Interfaces** | CLI (`check` / `patch` / `diff` / `export` / `changelog`), Interactive TUI (`docsync ui`), CI/CD Gate, MCP Server (Cursor / Claude / Codex) |
| **IDE Plugin** | **[DocSync for JetBrains](https://github.com/tangchengxiang666/DocSync-JetBrains)** (IDEA / GoLand / PyCharm / WebStorm / Rider 2024.1+ — Git pre-commit gate, 1-click `.http` generation, inline drift annotations & native side-by-side diff) |

---

## Full Documentation

All advanced options, CLI flags, and integration guides live on the **[DocSync Documentation Website](https://docsync.tangchengxiang.win:8443)**:

- [Source-to-Source Diff (`docsync diff`) & Zero-Spec Export (`docsync export`)](https://docsync.tangchengxiang.win:8443/#docs/diff)
- [Incremental Scanning (`--git-diff` / `--git-staged` / `--file`)](https://docsync.tangchengxiang.win:8443/#docs/incremental)
- [Apifox Sync, In-Place Merge (`--apply`) & Zombie Deprecation (`--mark-zombies-deprecated`)](https://docsync.tangchengxiang.win:8443/#docs/patch)
- [API Changelog & Webhook Notifications (`docsync changelog`)](https://docsync.tangchengxiang.win:8443/#docs/changelog)
- [`.docsyncrc.yaml` Configuration & Unified `--ignore-file` Rules](https://docsync.tangchengxiang.win:8443/#docs/config)
- [GitHub Actions & GitLab CI Templates](https://docsync.tangchengxiang.win:8443/#docs/ci)
- [MCP Server Setup (Cursor / Claude / Codex)](https://docsync.tangchengxiang.win:8443/#docs/mcp)
- [JetBrains IDE Plugin Guide](https://docsync.tangchengxiang.win:8443/#plugin)
- [Accuracy Benchmark (`eval/` — 66 routes)](./eval/README.md)

---

## When to Use & Boundaries

- **Best fit**: Teams maintaining specs in **Apifox**, **Postman**, **YApi**, **ApiPost**, or standalone OpenAPI/Swagger files, or needing zero-startup CI breaking-change gates.
- **Static analysis boundary**: Does not execute runtime interceptors, `@RestControllerAdvice` wrappers, or custom serializers. Pair with runtime testers like [Schemathesis](https://github.com/schemathesis/schemathesis) when needed.
- **Auto-generated specs**: If your docs are already generated at runtime by `springdoc` / `swag` / FastAPI, daily syncing adds less value; use DocSync mainly for PR breaking-change checks.

## License

[MIT](./LICENSE)
