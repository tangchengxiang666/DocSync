package apifox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter"
	"github.com/tangchengxiang666/DocSync/internal/adapter/httputil"
	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Client talks to Apifox OpenAPI export/import APIs.
type Client struct {
	ProjectID  string
	ModuleID   int
	Token      string
	BaseURL    string
	APIVersion string
	HTTPClient *http.Client
	CacheTTL   time.Duration
}

// ImportOptions configures incremental import.
type ImportOptions struct {
	ModuleID          int
	TargetFolderID    int
	OverwriteBehavior string // OVERWRITE_EXISTING (default), AUTO_MERGE, KEEP_EXISTING, CREATE_NEW
	DryRun            bool
}

// ImportResult is the outcome of an import operation.
type ImportResult struct {
	Preview bool            `json:"preview,omitempty"`
	Raw     json.RawMessage `json:"raw,omitempty"`
}

func (c *Client) normalized() (*Client, error) {
	out := *c
	if out.Token == "" {
		out.Token = os.Getenv("APIFOX_ACCESS_TOKEN")
	}
	if out.Token == "" {
		out.Token = os.Getenv("APIFOX_TOKEN")
	}
	if out.Token == "" {
		return nil, fmt.Errorf("apifox access token is required (use --apifox-token or APIFOX_ACCESS_TOKEN)")
	}
	if strings.TrimSpace(out.ProjectID) == "" {
		return nil, fmt.Errorf("apifox project id is required")
	}
	if out.BaseURL == "" {
		out.BaseURL = "https://api.apifox.com"
	}
	out.BaseURL = strings.TrimRight(out.BaseURL, "/")
	bu, err := url.Parse(out.BaseURL)
	if err != nil || (bu.Scheme != "http" && bu.Scheme != "https") || bu.Host == "" {
		return nil, fmt.Errorf("invalid apifox base URL")
	}
	if out.APIVersion == "" {
		out.APIVersion = "2024-03-28"
	}
	if out.HTTPClient == nil {
		out.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &out, nil
}

func (c *Client) Load() (*ir.Contract, error) {
	nc, err := c.normalized()
	if err != nil {
		return nil, err
	}
	if cached, ok := loadApifoxCache(nc.BaseURL, nc.ProjectID, nc.ModuleID, nc.CacheTTL); ok {
		if contract, parseErr := openapi.LoadBytes(cached, true); parseErr == nil {
			return contract, nil
		}
	}
	exportReq := map[string]any{
		"scope": map[string]any{"type": "ALL"},
		"options": map[string]any{
			"includeApifoxExtensionProperties": false,
			"addFoldersToTags":                 false,
		},
		"oasVersion":   "3.0",
		"exportFormat": "JSON",
	}
	if nc.ModuleID > 0 {
		exportReq["moduleId"] = nc.ModuleID
	}
	body, err := json.Marshal(exportReq)
	if err != nil {
		return nil, err
	}
	apiURL := fmt.Sprintf("%s/v1/projects/%s/export-openapi?locale=zh-CN", nc.BaseURL, url.PathEscape(nc.ProjectID))
	data, err := nc.doRequest(context.Background(), http.MethodPost, apiURL, body)
	if err != nil {
		return nil, err
	}
	oas, err := unwrapOpenAPIData(data)
	if err != nil {
		return nil, err
	}
	if nc.CacheTTL > 0 {
		saveApifoxCache(nc.BaseURL, nc.ProjectID, nc.ModuleID, oas)
	}
	return openapi.LoadBytes(oas, true)
}

func (c *Client) ImportOpenAPI(ctx context.Context, patchJSON []byte, opts ImportOptions) (*ImportResult, error) {
	nc, err := c.normalized()
	if err != nil {
		return nil, err
	}
	behavior := strings.ToUpper(strings.TrimSpace(opts.OverwriteBehavior))
	if behavior == "" {
		behavior = "OVERWRITE_EXISTING"
	}
	reqBody := map[string]any{
		"input": string(patchJSON),
		"options": map[string]any{
			"endpointOverwriteBehavior":     behavior,
			"schemaOverwriteBehavior":       behavior,
			"updateFolderOfChangedEndpoint": false,
			"prependBasePath":               false,
			"deleteUnmatchedResources":      false,
		},
	}
	moduleID := opts.ModuleID
	if moduleID <= 0 {
		moduleID = nc.ModuleID
	}
	if moduleID > 0 {
		reqBody["moduleId"] = moduleID
	}
	if opts.TargetFolderID > 0 {
		reqBody["options"].(map[string]any)["targetEndpointFolderId"] = opts.TargetFolderID
	}
	if opts.DryRun {
		return &ImportResult{Preview: true, Raw: json.RawMessage(patchJSON)}, nil
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	apiURL := fmt.Sprintf("%s/v1/projects/%s/import-openapi?locale=zh-CN", nc.BaseURL, url.PathEscape(nc.ProjectID))
	data, err := nc.doRequest(ctx, http.MethodPost, apiURL, payload)
	if err != nil {
		return nil, err
	}
	InvalidateCache(nc.BaseURL, nc.ProjectID, moduleID)
	return &ImportResult{Raw: data}, nil
}

// Sync implements adapter.SyncAdapter by importing an OpenAPI patch.
func (c *Client) Sync(ctx context.Context, patchOAS []byte, opts adapter.SyncOptions) (*adapter.SyncResult, error) {
	behavior := strings.ToUpper(strings.TrimSpace(opts.OverwriteBehavior))
	res, err := c.ImportOpenAPI(ctx, patchOAS, ImportOptions{
		ModuleID:          c.ModuleID,
		TargetFolderID:    opts.TargetFolderID,
		OverwriteBehavior: behavior,
		DryRun:            opts.DryRun,
	})
	if err != nil {
		return nil, err
	}
	out := &adapter.SyncResult{Preview: res != nil && res.Preview}
	if res != nil && len(res.Raw) > 0 {
		out.RawDetail = string(res.Raw)
	}
	return out, nil
}

func (c *Client) doRequest(ctx context.Context, method, reqURL string, body []byte) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, method, reqURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("invalid apifox request URL")
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("X-Apifox-Api-Version", c.APIVersion)
	req.Header.Set("Content-Type", "application/json")

	hc := &httputil.Client{HTTP: c.HTTPClient}
	data, err := hc.DoRequest(ctx, req, c.Token)
	if err != nil {
		return nil, fmt.Errorf("apifox request: %w", err)
	}
	return json.RawMessage(data), nil
}

func unwrapOpenAPIData(data json.RawMessage) ([]byte, error) {
	var direct map[string]any
	if err := json.Unmarshal(data, &direct); err != nil {
		return nil, fmt.Errorf("parse apifox export: %w", err)
	}
	if _, ok := direct["openapi"]; ok {
		return data, nil
	}
	inner, ok := direct["data"]
	if !ok {
		return nil, fmt.Errorf("apifox export: missing openapi document")
	}
	switch v := inner.(type) {
	case string:
		return []byte(v), nil
	case map[string]any:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return b, nil
	default:
		return nil, fmt.Errorf("apifox export: unsupported data field type %T", inner)
	}
}
