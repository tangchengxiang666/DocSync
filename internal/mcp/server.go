package mcp

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
	"github.com/tangchengxiang666/DocSync/internal/config"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/reporter"
	"github.com/tangchengxiang666/DocSync/internal/runner"
)

// Server implements MCP over stdio JSON-RPC.
type Server struct {
	version       string
	legacyResults bool
}

func NewServer() *Server {
	return NewServerWithVersion("")
}

func NewServerWithVersion(ver string) *Server {
	v := strings.TrimSpace(strings.TrimPrefix(ver, "v"))
	if v == "" || v == "dev" {
		v = "0.7.10"
	}
	return &Server{version: v}
}

func (s *Server) Serve(in io.Reader, out io.Writer) error {
	br := bufio.NewReader(in)
	for {
		line, err := readMessage(br)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var req jsonRPCRequest
		var resp any
		var rpcErr *jsonRPCError
		switch err := json.Unmarshal(line, &req); {
		case err != nil && !json.Valid(line):
			req.ID = nil
			rpcErr = &jsonRPCError{Code: -32700, Message: "Parse error"}
		case err != nil || req.Method == "" || (req.JSONRPC != "" && req.JSONRPC != "2.0"):
			rpcErr = &jsonRPCError{Code: -32600, Message: "Invalid Request"}
		case strings.HasPrefix(req.Method, "notifications/") || len(req.ID) == 0:
			continue
		default:
			resp, rpcErr = s.dispatch(req)
		}
		if err := writeResponse(out, req.ID, resp, rpcErr); err != nil {
			return err
		}
	}
}

func readMessage(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(part) > maxMessageSize-len(line) {
			return nil, fmt.Errorf("message exceeds %d bytes", maxMessageSize)
		}
		// A single fragment remains valid until the next read in Serve.
		if len(line) == 0 && err == nil {
			return part, nil
		}
		line = append(line, part...)
		switch {
		case err == nil, err == io.EOF && len(line) > 0:
			return line, nil
		case err != bufio.ErrBufferFull:
			return nil, err
		}
	}
}

func writeResponse(out io.Writer, id json.RawMessage, result any, rpcErr *jsonRPCError) error {
	resp := jsonRPCResponse{JSONRPC: "2.0", ID: id, Result: result, Error: rpcErr}
	b, err := json.Marshal(resp)
	if err != nil {
		return fmt.Errorf("marshal response: %w", err)
	}
	b = append(b, '\n')
	n, err := out.Write(b)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return fmt.Errorf("write response: %w", err)
	}
	return nil
}

func (s *Server) dispatch(req jsonRPCRequest) (any, *jsonRPCError) {
	switch req.Method {
	case "initialize":
		var p initializeParams
		if len(req.Params) > 0 {
			if err := json.Unmarshal(req.Params, &p); err != nil {
				return nil, &jsonRPCError{Code: -32602, Message: "Invalid params"}
			}
		}
		version := negotiateProtocolVersion(strings.TrimSpace(p.ProtocolVersion))
		s.legacyResults = version == "2024-11-05" || version == "2025-03-26"
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "docsync", "version": s.version},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools := toolDefinitions()
		if s.legacyResults {
			for i, tool := range tools {
				if _, ok := tool["outputSchema"]; ok {
					tools[i] = maps.Clone(tool)
					delete(tools[i], "outputSchema")
				}
			}
		}
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p toolCallParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &jsonRPCError{Code: -32602, Message: "Invalid params"}
		}
		res, err := s.callTool(p.Name, p.Arguments)
		if err != nil {
			return toolResult{Content: []contentBlock{{Type: "text", Text: err.Error()}}, IsError: true}, nil
		}
		if s.legacyResults {
			res.StructuredContent = nil
		}
		return res, nil
	default:
		return nil, &jsonRPCError{Code: -32601, Message: "Method not found"}
	}
}

func driftProperties() map[string]any {
	return map[string]any{
		"src":                map[string]any{"type": "string"},
		"spec":               map[string]any{"type": "string"},
		"spec_url":           map[string]any{"type": "string"},
		"apifox_project_id":  map[string]any{"type": "string"},
		"apifox_token":       map[string]any{"type": "string"},
		"apifox_base_url":    map[string]any{"type": "string"},
		"postman_collection": map[string]any{"type": "string"},
		"postman_api_key":    map[string]any{"type": "string"},
		"postman_base_url":   map[string]any{"type": "string"},
		"yapi_url":           map[string]any{"type": "string"},
		"yapi_token":         map[string]any{"type": "string"},
		"yapi_project":       map[string]any{"type": "integer"},
		"yapi_cat":           map[string]any{"type": "string"},
		"apipost_project_id": map[string]any{"type": "string"},
		"apipost_token":      map[string]any{"type": "string"},
		"apipost_url":        map[string]any{"type": "string"},
		"git_diff_base":      map[string]any{"type": "string"},
		"git_staged":         map[string]any{"type": "boolean"},
		"format":             map[string]any{"type": "string", "enum": []string{"text", "markdown", "json"}},
		"lang":               map[string]any{"type": "string"},
		"config":             map[string]any{"type": "string"},
	}
}

func toolDefinitions() []map[string]any {
	checkSchema := map[string]any{
		"type":     "object",
		"required": []string{"src"},
		"oneOf": []map[string]any{
			{"required": []string{"spec"}},
			{"required": []string{"spec_url"}},
			{"required": []string{"apifox_project_id"}},
			{"required": []string{"postman_collection"}},
			{"required": []string{"yapi_url"}},
			{"required": []string{"apipost_project_id"}},
		},
		"properties": driftProperties(),
	}
	patchSchema := map[string]any{
		"type":     "object",
		"required": []string{"src"},
		"oneOf": []map[string]any{
			{"required": []string{"spec"}},
			{"required": []string{"spec_url"}},
			{"required": []string{"apifox_project_id"}},
			{"required": []string{"postman_collection"}},
			{"required": []string{"yapi_url"}},
			{"required": []string{"apipost_project_id"}},
		},
		"properties": map[string]any{
			"src":                map[string]any{"type": "string"},
			"spec":               map[string]any{"type": "string"},
			"spec_url":           map[string]any{"type": "string"},
			"apifox_project_id":  map[string]any{"type": "string"},
			"postman_collection": map[string]any{"type": "string"},
			"postman_api_key":    map[string]any{"type": "string"},
			"postman_base_url":   map[string]any{"type": "string"},
			"yapi_url":           map[string]any{"type": "string"},
			"yapi_token":         map[string]any{"type": "string"},
			"yapi_project":       map[string]any{"type": "integer"},
			"yapi_cat":           map[string]any{"type": "string"},
			"apipost_project_id": map[string]any{"type": "string"},
			"apipost_token":      map[string]any{"type": "string"},
			"apipost_url":        map[string]any{"type": "string"},
			"apifox_module_id":   map[string]any{"type": "integer"},
			"apifox_token":       map[string]any{"type": "string"},
			"apifox_base_url":    map[string]any{"type": "string"},
			"git_diff_base":      map[string]any{"type": "string"},
			"git_staged":         map[string]any{"type": "boolean"},
			"format":             map[string]any{"type": "string", "enum": []string{"json", "yaml"}},
			"endpoints":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"field_descriptions": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Optional AI-generated field/endpoint descriptions (key: field name, full path like requestBody.content, or 'METHOD /path')"},
			"lang":               map[string]any{"type": "string"},
			"config":             map[string]any{"type": "string"},
		},
	}
	syncSchema := map[string]any{
		"type":     "object",
		"required": []string{"src", "apifox_project_id"},
		"properties": map[string]any{
			"src":                map[string]any{"type": "string"},
			"apifox_project_id":  map[string]any{"type": "string"},
			"apifox_token":       map[string]any{"type": "string"},
			"apifox_base_url":    map[string]any{"type": "string"},
			"git_diff_base":      map[string]any{"type": "string"},
			"git_staged":         map[string]any{"type": "boolean"},
			"endpoints":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"target_folder_id":   map[string]any{"type": "integer"},
			"dry_run":            map[string]any{"type": "boolean", "default": true},
			"apifox_module_id":   map[string]any{"type": "integer"},
			"field_descriptions": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Optional AI-generated field/endpoint descriptions to fill missing descriptions before syncing to Apifox"},
			"lang":               map[string]any{"type": "string"},
			"config":             map[string]any{"type": "string"},
		},
	}
	syncAPISchema := map[string]any{
		"type":     "object",
		"required": []string{"src"},
		"properties": map[string]any{
			"src":                map[string]any{"type": "string"},
			"platform":           map[string]any{"type": "string", "enum": []string{"auto", "apifox", "postman", "yapi", "apipost", "spec"}},
			"dry_run":            map[string]any{"type": "boolean", "default": true},
			"spec":               map[string]any{"type": "string"},
			"spec_url":           map[string]any{"type": "string"},
			"apifox_project_id":  map[string]any{"type": "string"},
			"apifox_module_id":   map[string]any{"type": "integer"},
			"apifox_token":       map[string]any{"type": "string"},
			"apifox_base_url":    map[string]any{"type": "string"},
			"postman_collection": map[string]any{"type": "string"},
			"postman_api_key":    map[string]any{"type": "string"},
			"postman_base_url":   map[string]any{"type": "string"},
			"yapi_url":           map[string]any{"type": "string"},
			"yapi_token":         map[string]any{"type": "string"},
			"yapi_project":       map[string]any{"type": "integer"},
			"apipost_project_id": map[string]any{"type": "string"},
			"apipost_token":      map[string]any{"type": "string"},
			"apipost_url":        map[string]any{"type": "string"},
			"target_folder_path": map[string]any{"type": "string"},
			"target_folder_id":   map[string]any{"type": "integer"},
			"yapi_cat":           map[string]any{"type": "string"},
			"yapi_merge":         map[string]any{"type": "string"},
			"endpoints":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"field_descriptions": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
			"git_diff_base":      map[string]any{"type": "string"},
			"git_staged":         map[string]any{"type": "boolean"},
			"lang":               map[string]any{"type": "string"},
			"config":             map[string]any{"type": "string"},
		},
	}
	// Inline annotations on each tool definition so static analyzers and MCP clients
	// can inspect every hint directly without resolving shared variable references.
	// Read-only tools can load a remote spec, while sync tools may overwrite docs when dry_run=false.
	tools := []map[string]any{
		{
			"name":        "check_api_drift",
			"title":       "Check API Drift",
			"description": "Compare API code vs OpenAPI",
			"inputSchema": checkSchema,
			"annotations": map[string]any{
				"title":           "Check API Drift",
				"readOnlyHint":    true,
				"destructiveHint": false,
				"idempotentHint":  true,
				"openWorldHint":   true,
			},
		},
		{
			"name":        "generate_openapi_patch",
			"title":       "Generate OpenAPI Patch",
			"description": "Generate incremental OpenAPI patch",
			"inputSchema": patchSchema,
			"annotations": map[string]any{
				"title":           "Generate OpenAPI Patch",
				"readOnlyHint":    true,
				"destructiveHint": false,
				"idempotentHint":  true,
				"openWorldHint":   true,
			},
		},
		{
			"name":        "sync_to_apifox",
			"title":       "Sync to Apifox",
			"description": "Preview an Apifox sync or update existing API docs when dry_run=false",
			"inputSchema": syncSchema,
			"annotations": map[string]any{
				"title":           "Sync to Apifox",
				"readOnlyHint":    false,
				"destructiveHint": true,
				"idempotentHint":  false,
				"openWorldHint":   true,
			},
		},
		{
			"name":        "sync_api_docs",
			"title":       "Sync API Docs",
			"description": "Preview a sync or update a local spec, Apifox, Postman, YApi or ApiPost when dry_run=false",
			"inputSchema": syncAPISchema,
			"annotations": map[string]any{
				"title":           "Sync API Docs",
				"readOnlyHint":    false,
				"destructiveHint": true,
				"idempotentHint":  false,
				"openWorldHint":   true,
			},
		},
	}
	return append(tools, readTools...)
}

type toolArgs struct {
	Src               string            `json:"src"`
	Spec              string            `json:"spec"`
	SpecURL           string            `json:"spec_url"`
	ApifoxProjectID   string            `json:"apifox_project_id"`
	ApifoxModuleID    int               `json:"apifox_module_id"`
	ApifoxToken       string            `json:"apifox_token"`
	ApifoxBaseURL     string            `json:"apifox_base_url"`
	GitDiffBase       string            `json:"git_diff_base"`
	GitStaged         bool              `json:"git_staged"`
	Lang              string            `json:"lang"`
	Config            string            `json:"config"`
	Format            string            `json:"format"`
	Endpoints         []string          `json:"endpoints"`
	TargetFolderID    int               `json:"target_folder_id"`
	DryRun            *bool             `json:"dry_run"`
	FieldDescriptions map[string]string `json:"field_descriptions"`
	PostmanCollection string            `json:"postman_collection"`
	PostmanAPIKey     string            `json:"postman_api_key"`
	PostmanBaseURL    string            `json:"postman_base_url"`
	YApiURL           string            `json:"yapi_url"`
	YApiToken         string            `json:"yapi_token"`
	YApiProject       int               `json:"yapi_project"`
	YApiCat           string            `json:"yapi_cat"`
	YApiMerge         string            `json:"yapi_merge"`
	ApiPostProjectID  string            `json:"apipost_project_id"`
	ApiPostToken      string            `json:"apipost_token"`
	ApiPostURL        string            `json:"apipost_url"`
	Platform          string            `json:"platform"`
	TargetFolderPath  string            `json:"target_folder_path"`
}

var knownTools = func() map[string]bool {
	names := map[string]bool{}
	for _, def := range toolDefinitions() {
		names[def["name"].(string)] = true
	}
	return names
}()

func (s *Server) callTool(name string, raw json.RawMessage) (*toolResult, error) {
	if !knownTools[name] {
		return nil, fmt.Errorf("unknown tool %q", name)
	}
	for _, tool := range readTools {
		if tool["name"] == name {
			return callReadTool(name, tool["inputSchema"].(map[string]any), raw)
		}
	}
	var args toolArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("invalid tool arguments")
	}
	cfg, err := args.applyConfig(args.Src)
	if err != nil {
		return nil, err
	}
	lang, rules := args.Lang, cfg.Rules.ToFilterRules()
	if args.Src == "" {
		return nil, fmt.Errorf("src is required")
	}
	if err := validateGitArgs(args.GitDiffBase, args.GitStaged); err != nil {
		return nil, err
	}
	switch name {
	case "check_api_drift":
		code, scoped, err := runner.ParseCode(runner.ScanOptions{
			Src: args.Src, Lang: lang, GitDiffBase: args.GitDiffBase, GitStaged: args.GitStaged,
		})
		if err != nil {
			return nil, err
		}
		doc, err := runner.LoadDoc(mcpDocSource(args))
		if err != nil {
			return nil, err
		}
		rep := runner.CompareWithRules(code, doc, scoped, rules)
		outFmt := args.Format
		if outFmt == "" {
			outFmt = "text"
		}
		var buf strings.Builder
		switch outFmt {
		case "markdown":
			reporter.WriteMarkdown(&buf, rep)
		case "json":
			if err := reporter.WriteJSON(&buf, rep); err != nil {
				return nil, err
			}
		default:
			reporter.WriteText(&buf, rep, true)
		}
		return &toolResult{Content: []contentBlock{{Type: "text", Text: buf.String()}}, IsError: false}, nil
	case "generate_openapi_patch":
		code, scoped, err := runner.ParseCode(runner.ScanOptions{
			Src: args.Src, Lang: lang, GitDiffBase: args.GitDiffBase, GitStaged: args.GitStaged,
		})
		if err != nil {
			return nil, err
		}
		doc, err := runner.LoadDoc(mcpDocSource(args))
		if err != nil {
			return nil, err
		}
		patchFormat := args.Format
		if patchFormat == "" {
			patchFormat = "json"
		}
		b, sum, err := runner.PatchWithRules(code, doc, scoped, rules, patch.Options{
			Format:            patchFormat,
			Endpoints:         args.Endpoints,
			FieldDescriptions: args.FieldDescriptions,
		})
		if err != nil {
			return nil, err
		}
		summaryText := fmt.Sprintf("Generated %d endpoint(s).", sum.Count)
		if len(sum.MissingDescriptions) > 0 {
			summaryText += fmt.Sprintf("\nmissing_descriptions (%d): %s\nHint: pass field_descriptions to fill missing descriptions before syncing.",
				len(sum.MissingDescriptions), strings.Join(sum.MissingDescriptions, ", "))
		}
		return &toolResult{Content: []contentBlock{
			{Type: "text", Text: summaryText},
			{Type: "text", Text: string(b)},
		}, IsError: false}, nil
	case "sync_api_docs":
		return s.syncAPIDocs(args, lang, rules)
	case "sync_to_apifox":
		if args.ApifoxProjectID == "" {
			return nil, fmt.Errorf("apifox_project_id is required")
		}
		dryRun := true
		if args.DryRun != nil {
			dryRun = *args.DryRun
		}
		code, scoped, err := runner.ParseCode(runner.ScanOptions{
			Src: args.Src, Lang: lang, GitDiffBase: args.GitDiffBase, GitStaged: args.GitStaged,
		})
		if err != nil {
			return nil, err
		}
		doc, err := runner.LoadDoc(mcpDocSource(args))
		if err != nil {
			return nil, err
		}
		b, sum, err := runner.PatchWithRules(code, doc, scoped, rules, patch.Options{
			Format:            "json",
			Endpoints:         args.Endpoints,
			FieldDescriptions: args.FieldDescriptions,
		})
		if err != nil {
			return nil, err
		}
		if sum.Count == 0 {
			return &toolResult{Content: []contentBlock{{Type: "text", Text: "No drifted endpoints to sync."}}, IsError: false}, nil
		}
		res, err := (&apifox.Client{
			ProjectID: args.ApifoxProjectID, ModuleID: args.ApifoxModuleID, Token: args.ApifoxToken, BaseURL: args.ApifoxBaseURL,
		}).ImportOpenAPI(context.Background(), b, apifox.ImportOptions{
			ModuleID:       args.ApifoxModuleID,
			TargetFolderID: args.TargetFolderID,
			DryRun:         dryRun,
		})
		if err != nil {
			return nil, err
		}
		out, _ := json.MarshalIndent(res, "", "  ")
		return &toolResult{Content: []contentBlock{{Type: "text", Text: string(out)}}, IsError: false}, nil
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

func (args *toolArgs) hasDocument() bool {
	return args.Spec != "" || args.SpecURL != "" || args.ApifoxProjectID != "" ||
		args.PostmanCollection != "" || args.YApiURL != "" || args.ApiPostProjectID != ""
}

// applyConfig resolves local defaults without reading any remote document.
func (args *toolArgs) applyConfig(discoverFrom string) (*config.Config, error) {
	cfgPath := args.Config
	var err error
	if cfgPath == "" {
		cfgPath, err = config.Discover(cmp.Or(discoverFrom, "."))
		if err != nil {
			return nil, err
		}
	}
	cfg := &config.Config{}
	if cfgPath != "" {
		cfg, err = config.Load(cfgPath)
		if err != nil {
			return nil, err
		}
	}
	args.Src = cmp.Or(args.Src, cfg.Src)
	args.Lang = cmp.Or(args.Lang, cfg.Parser, "auto")
	args.ApifoxBaseURL = cmp.Or(args.ApifoxBaseURL, cfg.ApifoxBaseURL)
	mergeMCPConfigArgs(args, cfg)
	if !args.hasDocument() {
		args.Spec, args.SpecURL = cfg.Spec, cfg.SpecURL
		args.ApifoxProjectID = cfg.ApifoxProject
		args.PostmanCollection = cfg.PostmanCollection
		args.YApiURL = cfg.YApiURL
		args.YApiProject = cmp.Or(args.YApiProject, cfg.YApiProject)
		args.ApiPostProjectID = cfg.ApiPostProject
		args.ApiPostURL = cmp.Or(args.ApiPostURL, cfg.ApiPostURL)
	}
	return cfg, nil
}

func mergeMCPConfigArgs(args *toolArgs, cfg *config.Config) {
	if cfg == nil {
		return
	}
	if args.PostmanBaseURL == "" {
		args.PostmanBaseURL = cfg.PostmanBaseURL
	}
	if args.YApiMerge == "" {
		args.YApiMerge = cfg.YApiMerge
	}
	if args.TargetFolderPath == "" {
		if cfg.PostmanTargetFolder != "" {
			args.TargetFolderPath = cfg.PostmanTargetFolder
		}
		if cfg.ApiPostTargetFolder != "" && args.TargetFolderPath == "" {
			args.TargetFolderPath = cfg.ApiPostTargetFolder
		}
	}
	if args.YApiCat == "" {
		args.YApiCat = cfg.YApiCat
	}
	if args.TargetFolderID == 0 && cfg.ApifoxTargetFolder > 0 {
		args.TargetFolderID = cfg.ApifoxTargetFolder
	}
	if args.ApifoxModuleID == 0 && cfg.ApifoxModuleID > 0 {
		args.ApifoxModuleID = cfg.ApifoxModuleID
	}
}

func validateGitArgs(gitDiff string, gitStaged bool) error {
	if gitDiff != "" && gitStaged {
		return fmt.Errorf("git_diff_base and git_staged are mutually exclusive")
	}
	return nil
}
