# DocSync

[简体中文](./README.md) | English

[![Release](https://img.shields.io/github/v/release/tangchengxiang666/DocSync)](https://github.com/tangchengxiang666/DocSync/releases)
[![CI](https://github.com/tangchengxiang666/DocSync/actions/workflows/ci.yml/badge.svg)](https://github.com/tangchengxiang666/DocSync/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](./LICENSE)

**Check whether your backend code matches your OpenAPI / Swagger / Apifox documentation, and sync changed endpoints back to Apifox.**

Zero-runtime static analysis — no server startup required. Detects breaking contract drifts (type changes, removed response fields, new required params), generates minimal incremental OpenAPI patches, and syncs safely to Apifox. Supports **Spring Boot (Java & Kotlin)**, **Gin**, **FastAPI**, **Flask**, **NestJS**, and **Express** across **Swagger 2.0 / OpenAPI 3.0 & 3.1**, via CLI, interactive TUI, CI gates, MCP Server, and the open-source [JetBrains IDE plugin](https://github.com/tangchengxiang666/DocSync-JetBrains).

![DocSync End-to-End Workflow: Code Diff -> Drift Report -> Incremental Patch -> Apifox Sync](./docs/assets/demo-workflow.svg)

## Key Features

- **Pure Go, Zero CGO, Multi-Framework**: static parsers for **Spring Boot (Java & Kotlin)**, **Gin (Go)**, **FastAPI (Python)**, **Flask (Python)**, **NestJS (TypeScript)**, and **Express (JS/TS)** (`--lang auto`), featuring multi-core `WalkDir` parsing, persistent local AST caching, concurrent code + remote spec loading, and short-TTL Apifox export caching
- **Swagger 2.0 / OpenAPI 3.0 / OpenAPI 3.1**: full compatibility with `basePath`, `in: body`/`formData`, OAS 3.1 `type: ["string", "null"]`, nullable `anyOf`/`oneOf`, and sibling `$ref` descriptions
- **Accuracy Benchmark (`eval/`)**: reproducible cross-language Precision / Recall / F1 evaluation suite (`go test -v ./eval/...`)
- **Multiple Spec Sources & Smart Global Headers**: load OpenAPI 3.0 (JSON / YAML) from local files, remote HTTP(S) URLs, or Apifox projects; automatically avoids false-positive removals for gateway/auth headers and preserves them on sync
- **Structured Drift Classification**:
  - `BREAKING`: removed response fields, type changes, newly required request fields/parameters, optional-to-required changes
  - `WARNING`: undocumented endpoints, newly added optional request fields or response fields, path parameter name mismatches
  - `ZOMBIE`: stale endpoints that exist in docs but were removed from code
- **Precision Incremental Scanning**: `--git-diff`, `--git-staged`, and `--file` scan only affected controllers (with reverse DTO/VO dependency graph tracing)
- **Rich Incremental Patch (`patch`)**: 4-tier field & endpoint description extraction (`@Schema` / `@Operation` / JavaDoc / comments + existing doc preservation + MCP overrides), reusable `components.schemas` + `$ref` shared models, and targeted Apifox sync (`--apifox-module`, `--target-folder`)
- **Interactive TUI (`ui`)**: Bubble Tea terminal UI with severity filtering, search, live patch preview, module/folder picker, and live Apifox sync progress bar
- **Open-Source JetBrains IDE Plugin ([DocSync-JetBrains](https://github.com/tangchengxiang666/DocSync-JetBrains))**: gutter icons across IntelliJ IDEA / GoLand / PyCharm / WebStorm for 1-click sync & preview, split-pane drift explorer, jump-to-controller & DTO/VO field navigation, and multi-module auto-grouping sync
- **Native MCP Server (`mcp`)**: stdio MCP server exposing `check_api_drift`, `generate_openapi_patch`, and `sync_to_apifox` for Cursor / Claude / Codex
- **Auto Localized Output**: automatically adapts to OS language (`zh` / `en`) with `--ui-lang zh|en` override

## End-to-End Demo (`examples/spring-boot-demo`)

Suppose a backend PR makes 3 changes while the OpenAPI / Apifox spec is still outdated:
1. Changes `PageQueryDTO.startTime` from `Long` to `String` (breaking change)
2. Adds `auditorAvatarId` to `ReportPageVO`
3. Adds `POST /social/report/export` and deletes `DELETE /social/report/legacy`

### 1. Detect Drift (`docsync check`)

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
> Exits with code `1` on `BREAKING` changes so CI blocks the PR before frontend integration breaks.

### 2. Generate Incremental Patch (`docsync patch`)

Includes **only** the 2 drifted endpoints with reusable `components.schemas` + `$ref` (untouched endpoints are never emitted):

```json
{
  "openapi": "3.0.3",
  "paths": {
    "/social/report/page": { "post": { "requestBody": { "content": { "application/json": { "schema": { "$ref": "#/components/schemas/PageQueryDTO" } } } } } },
    "/social/report/export": { "post": { "requestBody": { "content": { "application/json": { "schema": { "$ref": "#/components/schemas/PageQueryDTO" } } } } } }
  },
  "components": {
    "schemas": {
      "PageQueryDTO": { "type": "object", "properties": { "startTime": { "type": "string" }, "pageNo": { "type": "integer" }, "pageSize": { "type": "integer" } } },
      "ReportPageVO": { "type": "object", "properties": { "id": { "type": "integer" }, "title": { "type": "string" }, "auditorAvatarId": { "type": "integer" } } }
    }
  }
}
```

### 3. Sync Safely Back to Apifox (`docsync patch --sync-apifox`)

```bash
docsync patch --src ./src/main/java --apifox-project 7319597 --sync-apifox --apifox-overwrite AUTO_MERGE
```
- Updates `POST /social/report/page` (`startTime -> string`, adds `auditorAvatarId`) and creates `POST /social/report/export` with shared `$ref` schemas;
- Leaves all untouched endpoints and existing auth headers intact; re-running `docsync check` reports 0 breaking drifts.

## Installation (No Source Code Required)

### Option 1: One-Line Prebuilt Binary Install (Recommended)

```bash
# macOS / Linux
curl -fsSL https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.sh | sh
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/tangchengxiang666/DocSync/main/install.ps1 | iex
```

You can also download prebuilt archives directly from [GitHub Releases](https://github.com/tangchengxiang666/DocSync/releases).

### Option 2: Go Install

```bash
go install github.com/tangchengxiang666/DocSync/cmd/docsync@latest
```

### Option 3: Docker

```bash
docker run --rm -v "$PWD:/work" -w /work \
  ghcr.io/tangchengxiang666/docsync:latest check \
  --src ./src/main/java --spec ./openapi.yaml
```

### Verify Installation

```bash
docsync --version
```

## 10-Second Demo

```bash
docsync check \
  --src examples/spring-boot-demo/src/main/java \
  --spec examples/spring-boot-demo/openapi.yaml \
  --format text --no-color
```

The demo project intentionally includes 1 Breaking change, 1 Warning, 1 Zombie endpoint, and 1 fully matching endpoint.

## CLI Reference

```text
docsync init   # Auto-detect framework & existing spec to generate .docsyncrc.yaml only
docsync check  --src <dir> (--spec | --spec-url | --apifox-project) [flags]
docsync patch  --src <dir> (--spec | --spec-url | --apifox-project) [flags]
docsync ui     # Launch interactive terminal UI (TUI) to filter drifts, preview patches & sync Apifox
docsync mcp    # Start MCP server over stdio
```

> **Localized Output**: Automatically detects OS language (`zh` / `en`), or override globally with `--ui-lang zh|en` or `DOCSYNC_LANG=zh|en`.

### Shared Flags (`check` / `patch`)

| Flag | Description |
|------|-------------|
| `--src` | Source root directory (optional when set in `.docsyncrc.yaml`) |
| `--lang` | Parser: `auto` (default), `spring-boot`, `gin`, `fastapi`, `flask`, `nestjs`, `express` |
| `--config` | Explicit path to `.docsyncrc.yaml` (auto-discovered upward by default) |
| `--spec` | Local OpenAPI 3.0 file (mutually exclusive with `--spec-url` / `--apifox-project`) |
| `--spec-url` | Remote OpenAPI HTTP(S) URL |
| `--spec-header` | Extra HTTP header for `--spec-url` (`Key:Value`, repeatable) |
| `--apifox-project` | Apifox project ID |
| `--apifox-module` | Apifox target module ID (for multi-module projects) |
| `--apifox-token` | Apifox access token (or `APIFOX_ACCESS_TOKEN` env var) |
| `--apifox-base-url` | Apifox API base URL (default `https://api.apifox.com`) |
| `--git-diff` | Incremental scan against a git base ref (e.g. `origin/main`) |
| `--git-staged` | Scan staged git changes only |
| `--file` | Limit scan to specific source file(s), repeatable |
| `--cache-ttl` / `--no-cache` | Local Apifox export cache TTL in seconds (default 45s; auto-invalidated on sync) |

### `check` Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--format` | `text` | Output format: `text`, `markdown`, `json` |
| `--fail-on` | `breaking` | Fail threshold: `breaking`, `warning`, `none` |
| `--no-color` | `false` | Disable ANSI colors |

**Exit codes**: `0` passed; `1` threshold exceeded (`--fail-on`); `2` invalid flags or runtime error.

### `patch` Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--output` | stdout | Output file path for generated OpenAPI patch |
| `--format` | `json` | Patch format: `json` or `yaml` |
| `--endpoints` | all drifted | Filter specific endpoints, e.g. `POST /social/report/page` |
| `--sync-apifox` | `false` | Import incremental patch into Apifox |
| `--target-folder` | | Target Apifox folder ID |
| `--dry-run` | `false` | Preview Apifox import without writing |

## Apifox & Incremental Patch

```bash
export APIFOX_ACCESS_TOKEN="APS-xxxxxxxx"

# Compare source code against an Apifox project
docsync check --src ./src/main/java --apifox-project YOUR_PROJECT_ID

# Generate an incremental patch and preview Apifox import (no remote write)
docsync patch --src ./src/main/java --spec ./openapi.yaml --sync-apifox \
  --apifox-project YOUR_PROJECT_ID --dry-run
```

## Incremental `git diff` Mode

```bash
docsync check --src ./src/main/java --spec ./openapi.yaml --git-diff origin/main
docsync check --src ./src/main/java --spec ./openapi.yaml --git-staged
```

## Configuration (`.docsyncrc.yaml`)

Run `docsync init` in any existing project root to auto-detect your framework & spec and generate `.docsyncrc.yaml` (or pass `--apifox-project` / `--spec-url`):

```bash
docsync init
docsync check
```

Example config:

```yaml
parser: auto            # auto | spring-boot | gin | fastapi | flask | nestjs | express
src: ./examples/spring-boot-demo/src/main/java
spec: ./examples/spring-boot-demo/openapi.yaml
format: text
fail_on: breaking
rules:
  ignore_paths:
    - /internal/**
  ignore_endpoints:
    - "DELETE /social/report/legacy"
  ignore_fields:
    - "*.traceId"
  ignore_zombies: false
  severity_overrides:
    type_changed: warning
```

**Precedence**: explicit CLI flags > config file > built-in defaults. Relative `src` and `spec` paths are resolved relative to the config file directory.

## When to Use & Boundaries

- **Best fit**:
  - Teams maintaining API specs in **Apifox** or contract-first OpenAPI repositories where docs easily drift behind code;
  - Teams wanting **zero-runtime CI breaking-change gates** in milliseconds without booting microservices, databases, or auth stacks;
  - AI coding workflows (Cursor / Claude / Codex) syncing incremental patches via MCP.
- **Known boundaries**:
  - **Static analysis vs runtime testing**: DocSync does not execute runtime interceptors, global exception wrappers (`@RestControllerAdvice`), or custom runtime serializers. Pair it with runtime contract testers like **Schemathesis** if you need live HTTP response verification.
  - **Code-generated docs**: if your docs are always generated at runtime by `springdoc`, `swag`, or FastAPI without external spec maintenance, DocSync's sync value is smaller (still useful for zero-runtime CI breaking-change checks against a baseline spec).

## Companion JetBrains IDE Plugin

> The companion **DocSync for JetBrains** plugin (IntelliJ IDEA, GoLand, PyCharm, WebStorm 2024.1+) is open-sourced at **[tangchengxiang666/DocSync-JetBrains](https://github.com/tangchengxiang666/DocSync-JetBrains)**. Download the latest `.zip` from [Releases](https://github.com/tangchengxiang666/DocSync-JetBrains/releases) and install via `Settings → Plugins → ⚙️ → Install Plugin from Disk...`.

- **Multi-Language Gutter Icons**: 1-click sync/preview/check next to Spring Boot (`.java`), Gin (`.go`), FastAPI (`.py`), and NestJS (`.ts`) routes
- **Visual Drift Explorer**: grouped multi-module scanning & batch sync, auto-save before scan/sync, optional description-drift toggle, and right-click ignore rules
- **Instant Source Navigation**: double-click endpoints or DTO/VO fields (with generic unwrapping for Java/Spring) to jump straight to source

## MCP Server (Cursor / Claude / Codex)

Add DocSync to your MCP client configuration:

```json
{
  "mcpServers": {
    "docsync": {
      "command": "docsync",
      "args": ["mcp"],
      "env": {
        "APIFOX_ACCESS_TOKEN": "APS-xxxxxxxx"
      }
    }
  }
}
```

Exposed MCP tools:
- `check_api_drift`: detect drift between source code and OpenAPI / URL / Apifox
- `generate_openapi_patch`: generate an OpenAPI 3.0.3 patch for drifted endpoints only
- `sync_to_apifox`: safely sync incremental patches to Apifox (`dry_run` defaults to `true`)

## GitHub Action

```yaml
name: API DocSync Check
on: [pull_request]

jobs:
  docsync:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0
      - uses: tangchengxiang666/DocSync/action@v0.5.0
        with:
          src: ./src/main/java
          spec: ./openapi.yaml
          git-diff: origin/${{ github.base_ref }}
          fail-on: breaking
```

`action/action.yml` automatically downloads the prebuilt release binary for fast CI execution and supports `spec-url`, `apifox-project`, `apifox-token`, `git-diff`, `lang`, `config`, and `version`.

## Architecture

```text
cmd/docsync          CLI (cobra) + init / check / patch / ui / mcp subcommands
internal/parser      Multi-language concurrent parsers (Spring Boot + AST cache / Gin / FastAPI / NestJS) -> IR
internal/config      .docsyncrc.yaml discovery, loading & validation
internal/diff        IR drift engine (CompareScoped / smart global headers) & rule filter
internal/adapter     OpenAPI file / HTTP(S) URL / Apifox (short-TTL cache + auto-invalidation) -> IR
internal/patch       Incremental OpenAPI 3.0.3 patch (4-tier descriptions + components.schemas $ref)
internal/tui         Bubble Tea interactive terminal UI (docsync ui)
internal/i18n        OS locale auto-detection & zh/en localization
internal/progress    TTY progress bar
internal/gitdiff     Safe git changed-files enumeration
internal/mcp         Pure Go stdio MCP server (JSON-RPC 2.0)
internal/reporter    text / markdown / json report formatters
internal/ir          Unified API contract intermediate representation
```

## License

[MIT](./LICENSE)
