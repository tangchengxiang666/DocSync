package apipost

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
	"github.com/tangchengxiang666/DocSync/internal/adapter/cache"
	"github.com/tangchengxiang666/DocSync/internal/adapter/httputil"
	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

// Client talks to ApiPost OpenAPI gateway.
type Client struct {
	ProjectID         string
	Token             string
	BaseURL           string
	OverwriteBehavior string
	HTTPClient        *http.Client
	CacheTTL          time.Duration
}

func (c *Client) normalized() (*Client, error) {
	out := *c
	if out.Token == "" {
		out.Token = os.Getenv("APIPOST_TOKEN")
	}
	if out.Token == "" {
		return nil, fmt.Errorf("apipost token is required (use --apipost-token or APIPOST_TOKEN)")
	}
	if strings.TrimSpace(out.ProjectID) == "" {
		return nil, fmt.Errorf("apipost project id is required")
	}
	if out.BaseURL == "" {
		out.BaseURL = "https://open.apipost.net"
	}
	out.BaseURL = strings.TrimRight(out.BaseURL, "/")
	if out.OverwriteBehavior == "" {
		out.OverwriteBehavior = "OVERWRITE_EXISTING"
	}
	if out.HTTPClient == nil {
		out.HTTPClient = &http.Client{Timeout: httputil.DefaultTimeout}
	}
	return &out, nil
}

func (c *Client) cacheKey() string {
	return fmt.Sprintf("%s|%s", c.BaseURL, c.ProjectID)
}

func (c *Client) Load() (*ir.Contract, error) {
	nc, err := c.normalized()
	if err != nil {
		return nil, err
	}
	key := nc.cacheKey()
	if data, ok := cache.Load("apipost", key, nc.CacheTTL); ok {
		if contract, parseErr := unwrapAndLoad(data); parseErr == nil {
			return contract, nil
		}
	}
	exportURL := nc.BaseURL + "/open/apis/project/export_openapi"
	body := map[string]any{"project_id": nc.ProjectID}
	payload, _ := json.Marshal(body)
	data, err := nc.doJSON(context.Background(), http.MethodPost, exportURL, payload)
	if err != nil {
		return nil, err
	}
	data, err = parseApiPostPayload(data, nc.Token)
	if err != nil {
		return nil, err
	}
	oas, err := unwrapOAS(data)
	if err != nil {
		return nil, err
	}
	if nc.CacheTTL > 0 {
		cache.Save("apipost", key, oas)
	}
	return openapi.LoadBytes(oas, true)
}

// Sync imports an OpenAPI patch via ApiPost gateway.
func (c *Client) Sync(ctx context.Context, patchOAS []byte, opts adapter.SyncOptions) (*adapter.SyncResult, error) {
	nc, err := c.normalized()
	if err != nil {
		return nil, err
	}
	patch := patchOAS
	if cat := strings.TrimSpace(opts.TargetFolderPath); cat != "" {
		patch, err = injectFolderTags(patchOAS, cat)
		if err != nil {
			return nil, err
		}
	}
	if opts.DryRun {
		return &adapter.SyncResult{Preview: true, RawDetail: string(patch)}, nil
	}
	behavior := strings.ToUpper(strings.TrimSpace(opts.OverwriteBehavior))
	if behavior == "" {
		behavior = strings.ToUpper(nc.OverwriteBehavior)
	}
	importURL := nc.BaseURL + "/open/apis/project/import_openapi"
	reqBody := map[string]any{
		"project_id":           nc.ProjectID,
		"openapi":              json.RawMessage(patch),
		"overwrite_behavior":   behavior,
		"target_folder":        opts.TargetFolderPath,
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}
	data, err := nc.doJSON(ctx, http.MethodPost, importURL, payload)
	if err != nil {
		return nil, err
	}
	if _, err := parseApiPostPayload(data, nc.Token); err != nil {
		return nil, err
	}
	cache.Invalidate("apipost", nc.cacheKey())
	return &adapter.SyncResult{RawDetail: string(data)}, nil
}

func (c *Client) doJSON(ctx context.Context, method, reqURL string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, reqURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("invalid apipost request URL")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Apipost-Token", c.Token)
	hc := &httputil.Client{HTTP: c.HTTPClient}
	return hc.DoRequest(ctx, req, c.Token)
}

func parseApiPostPayload(data []byte, token string) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return data, nil
	}
	if _, ok := root["openapi"]; ok {
		return data, nil
	}
	if msg, bad := apiPostBizError(root); bad {
		return nil, fmt.Errorf("apipost api error: %s", httputil.RedactSecrets(msg, token))
	}
	return data, nil
}

func apiPostBizError(root map[string]any) (string, bool) {
	if ec, ok := root["errcode"]; ok {
		if !numOK(ec, 0) {
			return pickMsg(root), true
		}
	}
	if code, ok := root["code"]; ok {
		if !numOK(code, 0) && !numOK(code, 200) {
			return pickMsg(root), true
		}
	}
	return "", false
}

func numOK(v any, want int) bool {
	switch x := v.(type) {
	case float64:
		return int(x) == want
	case int:
		return x == want
	case json.Number:
		n, _ := x.Int64()
		return int(n) == want
	default:
		return false
	}
}

func pickMsg(root map[string]any) string {
	for _, k := range []string{"msg", "message", "errmsg"} {
		if s, ok := root[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return "request failed"
}

func unwrapOAS(data []byte) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	if _, ok := root["openapi"]; ok {
		return data, nil
	}
	if inner, ok := root["data"]; ok {
		switch v := inner.(type) {
		case string:
			return []byte(v), nil
		case map[string]any:
			b, err := json.Marshal(v)
			return b, err
		}
	}
	return data, nil
}

func unwrapAndLoad(data []byte) (*ir.Contract, error) {
	oas, err := unwrapOAS(data)
	if err != nil {
		return nil, err
	}
	return openapi.LoadBytes(oas, true)
}

func injectFolderTags(patch []byte, folder string) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(patch, &doc); err != nil {
		return nil, err
	}
	paths, _ := doc["paths"].(map[string]any)
	for _, pi := range paths {
		pItem, _ := pi.(map[string]any)
		for method, oi := range pItem {
			if !isHTTPMethod(strings.ToUpper(method)) {
				continue
			}
			op, _ := oi.(map[string]any)
			if op == nil {
				continue
			}
			tags, _ := op["tags"].([]any)
			if len(tags) == 0 {
				op["tags"] = []any{folder}
			}
			op["x-apipost-folder"] = folder
		}
	}
	return json.Marshal(doc)
}

func isHTTPMethod(m string) bool {
	switch m {
	case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

// Ensure Client satisfies adapter.SyncAdapter at compile time.
var _ adapter.SyncAdapter = (*Client)(nil)

// ParseBaseURL validates optional custom gateway URL.
func ParseBaseURL(raw string) (string, error) {
	if raw == "" {
		return "https://open.apipost.net", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid apipost URL")
	}
	return strings.TrimRight(raw, "/"), nil
}
