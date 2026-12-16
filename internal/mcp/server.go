package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
	"github.com/tangchengxiang666/DocSync/internal/config"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/reporter"
	"github.com/tangchengxiang666/DocSync/internal/runner"
)

// Server implements MCP over stdio JSON-RPC.
type Server struct {
	log     io.Writer
	version string
}

func NewServer() *Server {
	return NewServerWithVersion("0.5.1")
}

func NewServerWithVersion(ver string) *Server {
	v := strings.TrimSpace(strings.TrimPrefix(ver, "v"))
	if v == "" || v == "dev" {
		v = "0.5.1"
	}
	return &Server{log: os.Stderr, version: v}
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
		if err := json.Unmarshal(line, &req); err != nil {
			s.writeResponse(out, nil, nil, &jsonRPCError{Code: -32700, Message: "Parse error"})
			continue
		}
		if req.JSONRPC != "" && req.JSONRPC != "2.0" {
			s.writeResponse(out, req.ID, nil, &jsonRPCError{Code: -32600, Message: "Invalid Request"})
			continue
		}
		if strings.HasPrefix(req.Method, "notifications/") || (req.Method != "" && len(req.ID) == 0) {
			continue
		}
		resp, rpcErr := s.dispatch(req)
		if len(req.ID) == 0 {
			continue
		}
		s.writeResponse(out, req.ID, resp, rpcErr)
	}
}

func readMessage(r *bufio.Reader) ([]byte, error) {
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > maxMessageSize {
			return nil, fmt.Errorf("message exceeds %d bytes", maxMessageSize)
		}
		if len(line) > 0 {
			return line, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

func (s *Server) writeResponse(out io.Writer, id json.RawMessage, result any, rpcErr *jsonRPCError) {
	resp := jsonRPCResponse{JSONRPC: "2.0", ID: id, Result: result, Error: rpcErr}
	b, err := json.Marshal(resp)
	if err != nil {
		fmt.Fprintf(s.log, "marshal response: %v\n", err)
		return
	}
	b = append(b, '\n')
	_, _ = out.Write(b)
}

func (s *Server) dispatch(req jsonRPCRequest) (any, *jsonRPCError) {
	switch req.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "docsync", "version": s.version},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil
	case "tools/call":
		var p toolCallParams
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &jsonRPCError{Code: -32602, Message: "Invalid params"}
		}
		res, err := s.callTool(p.Name, p.Arguments)
		if err != nil {
			return toolResult{Content: []contentBlock{{Type: "text", Text: err.Error()}}, IsError: true}, nil
		}
		return res, nil
	default:
		return nil, &jsonRPCError{Code: -32601, Message: "Method not found"}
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
		},
		"properties": map[string]any{
			"src":               map[string]any{"type": "string"},
			"spec":              map[string]any{"type": "string"},
			"spec_url":          map[string]any{"type": "string"},
			"apifox_project_id": map[string]any{"type": "string"},
			"apifox_token":      map[string]any{"type": "string"},
			"apifox_base_url":   map[string]any{"type": "string"},
			"git_diff_base":     map[string]any{"type": "string"},
			"git_staged":        map[string]any{"type": "boolean"},
			"format":            map[string]any{"type": "string", "enum": []string{"text", "markdown", "json"}},
			"lang":              map[string]any{"type": "string"},
			"config":            map[string]any{"type": "string"},
		},
	}
	patchSchema := map[string]any{
		"type":     "object",
		"required": []string{"src"},
		"oneOf": []map[string]any{
			{"required": []string{"spec"}},
			{"required": []string{"spec_url"}},
			{"required": []string{"apifox_project_id"}},
		},
		"properties": map[string]any{
			"src":               map[string]any{"type": "string"},
			"spec":              map[string]any{"type": "string"},
			"spec_url":          map[string]any{"type": "string"},
			"apifox_project_id":  map[string]any{"type": "string"},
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
			"src":               map[string]any{"type": "string"},
			"apifox_project_id": map[string]any{"type": "string"},
			"apifox_token":      map[string]any{"type": "string"},
			"apifox_base_url":   map[string]any{"type": "string"},
			"git_diff_base":     map[string]any{"type": "string"},
			"git_staged":        map[string]any{"type": "boolean"},
			"endpoints":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"target_folder_id":  map[string]any{"type": "integer"},
			"dry_run":            map[string]any{"type": "boolean", "default": true},
			"apifox_module_id":   map[string]any{"type": "integer"},
			"field_descriptions": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Optional AI-generated field/endpoint descriptions to fill missing descriptions before syncing to Apifox"},
			"lang":               map[string]any{"type": "string"},
			"config":             map[string]any{"type": "string"},
		},
	}
	return []map[string]any{
		{"name": "check_api_drift", "description": "Compare API code vs OpenAPI", "inputSchema": checkSchema},
		{"name": "generate_openapi_patch", "description": "Generate incremental OpenAPI patch", "inputSchema": patchSchema},
		{"name": "sync_to_apifox", "description": "Sync drift patch to Apifox", "inputSchema": syncSchema},
	}
}

type toolArgs struct {
	Src             string   `json:"src"`
	Spec            string   `json:"spec"`
	SpecURL         string   `json:"spec_url"`
	ApifoxProjectID string   `json:"apifox_project_id"`
	ApifoxModuleID  int      `json:"apifox_module_id"`
	ApifoxToken     string   `json:"apifox_token"`
	ApifoxBaseURL   string   `json:"apifox_base_url"`
	GitDiffBase     string   `json:"git_diff_base"`
	GitStaged       bool     `json:"git_staged"`
	Lang            string   `json:"lang"`
	Config          string   `json:"config"`
	Format          string   `json:"format"`
	Endpoints         []string          `json:"endpoints"`
	TargetFolderID    int               `json:"target_folder_id"`
	DryRun            *bool             `json:"dry_run"`
	FieldDescriptions map[string]string `json:"field_descriptions"`
}

func (s *Server) callTool(name string, raw json.RawMessage) (*toolResult, error) {
	var args toolArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("invalid tool arguments")
	}
	lang, rules, err := mcpScanOptions(&args)
	if err != nil {
		return nil, err
	}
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
		doc, err := runner.LoadDoc(runner.DocSource{
			SpecFile: args.Spec, SpecURL: args.SpecURL,
			ApifoxProjectID: args.ApifoxProjectID, ApifoxToken: args.ApifoxToken, ApifoxBaseURL: args.ApifoxBaseURL,
		})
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
		doc, err := runner.LoadDoc(runner.DocSource{
			SpecFile: args.Spec, SpecURL: args.SpecURL,
			ApifoxProjectID: args.ApifoxProjectID, ApifoxToken: args.ApifoxToken, ApifoxBaseURL: args.ApifoxBaseURL,
		})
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
		doc, err := runner.LoadDoc(runner.DocSource{
			ApifoxProjectID: args.ApifoxProjectID, ApifoxModuleID: args.ApifoxModuleID, ApifoxToken: args.ApifoxToken, ApifoxBaseURL: args.ApifoxBaseURL,
		})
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

func mcpScanOptions(args *toolArgs) (lang string, rules diff.FilterRules, err error) {
	lang = args.Lang
	cfgPath := args.Config
	if cfgPath == "" {
		discoverFrom := "."
		if args.Src != "" {
			discoverFrom = args.Src
		}
		cfgPath, err = config.Discover(discoverFrom)
		if err != nil {
			return "", diff.FilterRules{}, err
		}
	}
	if cfgPath == "" {
		if lang == "" {
			lang = "auto"
		}
		return lang, diff.FilterRules{}, nil
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return "", diff.FilterRules{}, err
	}
	rules = cfg.Rules.ToFilterRules()
	if args.Src == "" && cfg.Src != "" {
		args.Src = cfg.Src
	}
	if lang == "" && cfg.Parser != "" {
		lang = cfg.Parser
	}
	if lang == "" {
		lang = "auto"
	}
	if args.ApifoxBaseURL == "" && cfg.ApifoxBaseURL != "" {
		args.ApifoxBaseURL = cfg.ApifoxBaseURL
	}
	explicitDoc := args.Spec != "" || args.SpecURL != "" || args.ApifoxProjectID != ""
	if explicitDoc {
		return lang, rules, nil
	}
	if cfg.Spec != "" {
		args.Spec = cfg.Spec
	}
	if cfg.SpecURL != "" {
		args.SpecURL = cfg.SpecURL
	}
	if args.ApifoxProjectID == "" {
		args.ApifoxProjectID = cfg.ApifoxProject
	}
	return lang, rules, nil
}

func validateGitArgs(gitDiff string, gitStaged bool) error {
	if gitDiff != "" && gitStaged {
		return fmt.Errorf("git_diff_base and git_staged are mutually exclusive")
	}
	return nil
}