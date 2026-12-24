package mcp

import "maps"

// These definitions are immutable. The dispatcher also uses the declared
// properties to reject unsupported parameters (including output and webhook).
var readTools = newReadTools()

func newReadTools() []map[string]any {
	str := map[string]any{"type": "string"}
	integer := map[string]any{"type": "integer"}
	boolean := map[string]any{"type": "boolean"}
	object := map[string]any{"type": "object"}
	stringsList := map[string]any{"type": "array", "items": str}
	entries := map[string]any{"type": []string{"array", "null"}, "items": object}
	input := func(props map[string]any) map[string]any {
		return map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	}
	output := func(props map[string]any, required ...string) map[string]any {
		return map[string]any{"type": "object", "properties": props, "required": required}
	}
	format := func(values ...string) map[string]any {
		return map[string]any{"type": "string", "enum": values, "default": values[0]}
	}
	source := map[string]any{
		"src":    map[string]any{"type": "string", "description": "Source directory. Defaults to src from the discovered or explicit config."},
		"config": map[string]any{"type": "string", "description": "Optional path to .docsyncrc.yaml or .docsyncrc.yml."},
		"files":  map[string]any{"type": "array", "items": str, "description": "Limit parsing to specific source files, relative to the source directory."},
		"lang":   str,
	}
	export := maps.Clone(source)
	export["format"] = format("json", "yaml", "yml")
	export["endpoints"] = map[string]any{"type": "array", "items": str, "description": "Filter by METHOD /path, e.g. GET /users/{id}."}
	export["field_descriptions"] = map[string]any{"type": "object", "additionalProperties": str, "description": "Fill missing descriptions by field name, field path or METHOD /path."}

	compare := maps.Clone(source)
	maps.Copy(compare, map[string]any{
		"base":               map[string]any{"type": "string", "description": "Baseline Git ref (branch, tag or commit)."},
		"head":               map[string]any{"type": "string", "description": "Target Git ref. Omit for WORKTREE."},
		"three_dot":          map[string]any{"type": "boolean", "description": "Use the merge base for a branch comparison."},
		"base_dir":           map[string]any{"type": "string", "description": "Baseline source directory instead of Git refs."},
		"head_dir":           map[string]any{"type": "string", "description": "Target directory. Defaults to src in directory mode."},
		"check_descriptions": boolean,
		"ignore_file":        str,
		"ui_lang":            map[string]any{"type": "string", "enum": []string{"auto", "en", "zh"}},
		"format":             format("json", "markdown", "text"),
	})
	diffInput := input(compare)
	diffInput["oneOf"] = []map[string]any{{"required": []string{"base"}}, {"required": []string{"base_dir"}}}
	log := driftProperties()
	maps.Copy(log, compare)
	log["apifox_module_id"] = integer
	log["format"] = format("markdown", "json")

	query := maps.Clone(source)
	query["method"] = map[string]any{"type": "string", "description": "HTTP method (case insensitive), or ALL for catch-all routes."}
	list := maps.Clone(query)
	list["keyword"] = map[string]any{"type": "string", "description": "Case-insensitive substring of path, summary, controller, handler or source file."}
	list["page"] = map[string]any{"type": "integer", "minimum": 1, "default": 1}
	list["page_size"] = map[string]any{"type": "integer", "minimum": 1, "maximum": maxPageSize, "default": defaultPageSize}
	query["path"] = map[string]any{"type": "string", "description": "Route from list_api_endpoints, e.g. /users/{id}. A concrete path is accepted for a unique match."}
	detailInput := input(query)
	detailInput["required"] = []string{"method", "path"}
	fields := map[string]any{
		"name": str, "method": str, "path": str, "summary": str, "controller": str,
		"methodName": str, "sourceFile": str, "line": integer,
	}
	required := []string{"name", "method", "path", "sourceFile", "line"}
	detail := maps.Clone(fields)
	detail["parameters"] = map[string]any{"type": "array", "items": object}
	detail["requestBody"] = output(map[string]any{"contentType": str, "required": boolean, "schema": object}, "contentType", "schema")
	detail["responses"] = map[string]any{"type": "object", "additionalProperties": object, "description": "Inline schemas keyed by response status."}
	detail["examples"] = output(map[string]any{"parameters": object, "requestBody": map[string]any{}, "responses": object}, "parameters", "responses")

	return []map[string]any{
		{
			"name":        "list_api_endpoints",
			"title":       "List API Endpoints",
			"description": "Search local source routes by keyword or HTTP method. Returns a stable page of endpoint names, paths and source locations. No API document needed.",
			"inputSchema": input(list),
			"outputSchema": output(map[string]any{
				"total": integer, "page": integer, "pageSize": integer, "hasMore": boolean,
				"endpoints": map[string]any{"type": "array", "items": output(fields, required...)},
			}, "total", "page", "pageSize", "hasMore", "endpoints"),
			"annotations": map[string]any{
				"title":           "List API Endpoints",
				"readOnlyHint":    true,
				"destructiveHint": false,
				"idempotentHint":  true,
				"openWorldHint":   false,
			},
		},
		{
			"name":         "get_api_detail",
			"title":        "Get API Detail",
			"description":  "Inspect one source route by method and path. Returns inline parameter, request and response schemas with illustrative examples. Does not call the endpoint.",
			"inputSchema":  detailInput,
			"outputSchema": output(detail, append(required, "parameters", "responses", "examples")...),
			"annotations": map[string]any{
				"title":           "Get API Detail",
				"readOnlyHint":    true,
				"destructiveHint": false,
				"idempotentHint":  true,
				"openWorldHint":   false,
			},
		},
		{
			"name":         "export_openapi",
			"title":        "Export OpenAPI",
			"description":  "Generate a full OpenAPI 3.0.3 document from source without a baseline document. Return JSON or YAML without writing a file.",
			"inputSchema":  input(export),
			"outputSchema": output(map[string]any{"openapi": str, "info": object, "paths": object, "components": object}, "openapi", "info", "paths"),
			"annotations": map[string]any{
				"title":           "Export OpenAPI",
				"readOnlyHint":    true,
				"destructiveHint": false,
				"idempotentHint":  true,
				"openWorldHint":   false,
			},
		},
		{
			"name":        "diff_api_contracts",
			"title":       "Diff API Contracts",
			"description": "Compare source contracts by Git base/head or base_dir/head_dir. Reports breaking changes as data. No API document required.",
			"inputSchema": diffInput,
			"outputSchema": output(map[string]any{
				"mode": str, "baseRef": str, "headRef": str, "checkedEndpoints": integer, "driftedEndpoints": integer,
				"breakingCount": integer, "warningCount": integer, "zombieCount": integer, "endpoints": map[string]any{"type": "array", "items": object},
			}, "mode", "baseRef", "headRef", "checkedEndpoints", "driftedEndpoints", "breakingCount", "warningCount", "zombieCount", "endpoints"),
			"annotations": map[string]any{
				"title":           "Diff API Contracts",
				"readOnlyHint":    true,
				"destructiveHint": false,
				"idempotentHint":  true,
				"openWorldHint":   false,
			},
		},
		{
			"name":         "generate_api_changelog",
			"title":        "Generate API Changelog",
			"description":  "Generate a frontend changelog from Git refs, two directories, or source vs one API document (including configured platforms). No webhook or file writes.",
			"inputSchema":  input(log),
			"outputSchema": output(map[string]any{"breaking": entries, "added": entries, "updated": entries, "deprecated": entries, "generatedAt": str}, "breaking", "added", "updated", "deprecated", "generatedAt"),
			"annotations": map[string]any{
				"title":           "Generate API Changelog",
				"readOnlyHint":    true,
				"destructiveHint": false,
				"idempotentHint":  true,
				"openWorldHint":   true,
			},
		},
		{
			"name":        "inspect_project",
			"title":       "Inspect Project",
			"description": "Inspect a local project, detect its parser and documents, and suggest YAML. Reports missing environment variable names only. Does not contact platforms or write files.",
			"inputSchema": input(map[string]any{
				"src":    map[string]any{"type": "string", "description": "Project root. Defaults to the config directory or current directory."},
				"config": source["config"],
			}),
			"outputSchema": output(map[string]any{
				"projectDir": str, "src": str, "parser": str, "configPath": str, "spec": str, "postmanCollection": str,
				"configuredPlatforms": stringsList, "missingEnv": stringsList, "recommendedConfig": str, "warnings": stringsList,
			}, "projectDir", "src", "parser", "configuredPlatforms", "missingEnv", "recommendedConfig", "warnings"),
			"annotations": map[string]any{
				"title":           "Inspect Project",
				"readOnlyHint":    true,
				"destructiveHint": false,
				"idempotentHint":  true,
				"openWorldHint":   false,
			},
		},
	}
}
