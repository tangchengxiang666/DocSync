package yapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter"
	"github.com/tangchengxiang666/DocSync/internal/adapter/cache"
	"github.com/tangchengxiang666/DocSync/internal/adapter/httputil"
	"github.com/tangchengxiang666/DocSync/internal/adapter/jsoninfer"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

const defaultConcurrency = 8

// Client talks to YApi open APIs.
type Client struct {
	BaseURL    string
	Token      string
	ProjectID  int
	Cat        string
	Merge      string
	HTTPClient *http.Client
	CacheTTL   time.Duration
}

type yapiResp struct {
	ErrCode int             `json:"errcode"`
	ErrMsg  string          `json:"errmsg"`
	Data    json.RawMessage `json:"data"`
}

func (c *Client) normalized() (*Client, error) {
	out := *c
	if out.Token == "" {
		out.Token = os.Getenv("YAPI_TOKEN")
	}
	if out.Token == "" {
		return nil, fmt.Errorf("yapi token is required (use --yapi-token or YAPI_TOKEN)")
	}
	if strings.TrimSpace(out.BaseURL) == "" {
		return nil, fmt.Errorf("yapi url is required")
	}
	out.BaseURL = strings.TrimRight(out.BaseURL, "/")
	if out.Merge == "" {
		out.Merge = "good"
	}
	if out.HTTPClient == nil {
		out.HTTPClient = &http.Client{Timeout: httputil.DefaultTimeout}
	}
	return &out, nil
}

func (c *Client) cacheKey() string {
	return fmt.Sprintf("%s|%s|%d|%s", c.BaseURL, c.Token, c.ProjectID, c.Cat)
}

func (c *Client) Load() (*ir.Contract, error) {
	nc, err := c.normalized()
	if err != nil {
		return nil, err
	}
	cacheKey := nc.cacheKey()
	if data, ok := cache.Load("yapi", cacheKey, nc.CacheTTL); ok {
		var contract ir.Contract
		if json.Unmarshal(data, &contract) == nil && len(contract.Endpoints) > 0 {
			return &contract, nil
		}
	}
	pid, basepath, err := nc.fetchProject()
	if err != nil {
		return nil, err
	}
	if nc.ProjectID == 0 {
		nc.ProjectID = pid
	}
	ids, err := nc.listInterfaceIDs()
	if err != nil {
		return nil, err
	}
	eps, err := nc.fetchInterfacesConcurrent(ids, basepath)
	if err != nil {
		return nil, err
	}
	contract := &ir.Contract{Endpoints: eps}
	if nc.CacheTTL > 0 {
		if b, err := json.Marshal(contract); err == nil {
			cache.Save("yapi", cacheKey, b)
		}
	}
	return contract, nil
}

func (c *Client) Sync(ctx context.Context, patchOAS []byte, opts adapter.SyncOptions) (*adapter.SyncResult, error) {
	nc, err := c.normalized()
	if err != nil {
		return nil, err
	}
	merge := strings.TrimSpace(opts.YApiMerge)
	if merge == "" {
		merge = nc.Merge
	}
	if merge == "" {
		merge = "good"
	}
	cat := strings.TrimSpace(opts.YApiCat)
	if cat == "" {
		cat = strings.TrimSpace(opts.TargetFolderPath)
	}
	if cat == "" {
		cat = nc.Cat
	}
	if cat != "" {
		if catID, convErr := strconv.Atoi(cat); convErr == nil {
			if name, err := nc.catNameForID(catID); err == nil && name != "" {
				cat = name
			}
		}
	}
	patch := patchOAS
	if cat != "" {
		patch, err = injectCatTags(patchOAS, cat)
		if err != nil {
			return nil, err
		}
	}
	if opts.DryRun {
		return &adapter.SyncResult{Preview: true, RawDetail: string(patch)}, nil
	}
	form := url.Values{}
	form.Set("type", "swagger")
	form.Set("merge", merge)
	form.Set("token", nc.Token)
	form.Set("json", string(patch))
	reqURL := nc.BaseURL + "/api/open/import_data"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	data, err := nc.doRequest(req)
	if err != nil {
		return nil, err
	}
	nc.invalidateCache()
	return &adapter.SyncResult{RawDetail: string(data)}, nil
}

func (c *Client) invalidateCache() {
	cache.Invalidate("yapi", c.cacheKey())
	z := *c
	z.ProjectID = 0
	cache.Invalidate("yapi", z.cacheKey())
}

func (c *Client) catNameForID(catID int) (string, error) {
	pid := c.ProjectID
	if pid == 0 {
		var err error
		pid, _, err = c.fetchProject()
		if err != nil {
			return "", err
		}
	}
	reqURL := fmt.Sprintf("%s/api/interface/list_menu?token=%s&project_id=%d", c.BaseURL, url.QueryEscape(c.Token), pid)
	req, _ := http.NewRequest(http.MethodGet, reqURL, nil)
	raw, err := c.doRequest(req)
	if err != nil {
		return "", err
	}
	var menu []struct {
		ID   int    `json:"_id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &menu); err != nil {
		return "", err
	}
	for _, cat := range menu {
		if cat.ID == catID {
			return cat.Name, nil
		}
	}
	return "", fmt.Errorf("yapi category id %d not found", catID)
}

func (c *Client) fetchProject() (projectID int, basepath string, err error) {
	reqURL := fmt.Sprintf("%s/api/project/get?token=%s", c.BaseURL, url.QueryEscape(c.Token))
	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	if err != nil {
		return 0, "", err
	}
	raw, err := c.doRequest(req)
	if err != nil {
		return 0, "", err
	}
	var data struct {
		ID       int    `json:"_id"`
		Basepath string `json:"basepath"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return 0, "", err
	}
	return data.ID, data.Basepath, nil
}

func (c *Client) listInterfaceIDs() ([]int, error) {
	if c.Cat != "" {
		if id, err := strconv.Atoi(c.Cat); err == nil {
			return c.listByCatID(id)
		}
		return c.listByCatName(c.Cat)
	}
	reqURL := fmt.Sprintf("%s/api/interface/list?token=%s&project_id=%d&limit=10000", c.BaseURL, url.QueryEscape(c.Token), c.ProjectID)
	req, _ := http.NewRequest(http.MethodGet, reqURL, nil)
	raw, err := c.doRequest(req)
	if err != nil {
		return nil, err
	}
	return parseIDList(raw)
}

func (c *Client) listByCatID(catID int) ([]int, error) {
	reqURL := fmt.Sprintf("%s/api/interface/list_cat?token=%s&catid=%d&page=1&limit=10000", c.BaseURL, url.QueryEscape(c.Token), catID)
	req, _ := http.NewRequest(http.MethodGet, reqURL, nil)
	raw, err := c.doRequest(req)
	if err != nil {
		return nil, err
	}
	return parseIDList(raw)
}

func (c *Client) listByCatName(name string) ([]int, error) {
	reqURL := fmt.Sprintf("%s/api/interface/list_menu?token=%s&project_id=%d", c.BaseURL, url.QueryEscape(c.Token), c.ProjectID)
	req, _ := http.NewRequest(http.MethodGet, reqURL, nil)
	raw, err := c.doRequest(req)
	if err != nil {
		return nil, err
	}
	var menu []struct {
		ID   int    `json:"_id"`
		Name string `json:"name"`
		List []struct {
			ID int `json:"_id"`
		} `json:"list"`
	}
	if err := json.Unmarshal(raw, &menu); err != nil {
		return nil, err
	}
	for _, cat := range menu {
		if cat.Name == name {
			var ids []int
			for _, it := range cat.List {
				ids = append(ids, it.ID)
			}
			return ids, nil
		}
	}
	return nil, fmt.Errorf("yapi category %q not found", name)
}

func parseIDList(raw json.RawMessage) ([]int, error) {
	type idRow struct {
		ID int `json:"_id"`
	}
	var paged struct {
		List []idRow `json:"list"`
	}
	if err := json.Unmarshal(raw, &paged); err == nil && paged.List != nil {
		var ids []int
		for _, it := range paged.List {
			ids = append(ids, it.ID)
		}
		return ids, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		if listAny, ok := obj["list"].([]any); ok {
			var ids []int
			for _, row := range listAny {
				m, _ := row.(map[string]any)
				if id, ok := m["_id"].(float64); ok {
					ids = append(ids, int(id))
				}
			}
			return ids, nil
		}
	}
	var list []idRow
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	var ids []int
	for _, it := range list {
		ids = append(ids, it.ID)
	}
	return ids, nil
}

func (c *Client) fetchInterfacesConcurrent(ids []int, basepath string) ([]ir.Endpoint, error) {
	sem := make(chan struct{}, defaultConcurrency)
	var (
		mu  sync.Mutex
		eps []ir.Endpoint
		wg  sync.WaitGroup
		errs []error
	)
	for _, id := range ids {
		wg.Add(1)
		go func(ifID int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ep, err := c.fetchInterface(ifID, basepath)
			if err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
				return
			}
			if ep != nil {
				mu.Lock()
				eps = append(eps, *ep)
				mu.Unlock()
			}
		}(id)
	}
	wg.Wait()
	if len(errs) > 0 {
		return eps, errs[0]
	}
	return eps, nil
}

func (c *Client) fetchInterface(id int, basepath string) (*ir.Endpoint, error) {
	reqURL := fmt.Sprintf("%s/api/interface/get?token=%s&id=%d", c.BaseURL, url.QueryEscape(c.Token), id)
	req, _ := http.NewRequest(http.MethodGet, reqURL, nil)
	raw, err := c.doRequest(req)
	if err != nil {
		return nil, err
	}
	return parseYApiInterface(raw, basepath)
}

func (c *Client) doRequest(req *http.Request) (json.RawMessage, error) {
	hc := &httputil.Client{HTTP: c.HTTPClient}
	data, err := hc.DoRequest(req.Context(), req, c.Token)
	if err != nil {
		return nil, err
	}
	var wrap yapiResp
	if err := json.Unmarshal(data, &wrap); err != nil {
		return nil, fmt.Errorf("yapi parse response: %w", err)
	}
	if wrap.ErrCode != 0 {
		msg := httputil.RedactSecrets(wrap.ErrMsg, c.Token)
		return nil, fmt.Errorf("yapi api error (errcode %d): %s", wrap.ErrCode, msg)
	}
	if len(wrap.Data) == 0 || string(wrap.Data) == "null" {
		return json.RawMessage("null"), nil
	}
	return wrap.Data, nil
}

func parseYApiInterface(raw json.RawMessage, basepath string) (*ir.Endpoint, error) {
	var detail map[string]any
	if err := json.Unmarshal(raw, &detail); err != nil {
		return nil, err
	}
	method, _ := detail["method"].(string)
	path, _ := detail["path"].(string)
	if method == "" || path == "" {
		return nil, nil
	}
	full := ir.JoinPaths(basepath, path)
	full = ir.NormalizeHTTPPath(full)
	ep := ir.Endpoint{Method: strings.ToUpper(method), Path: full}
	if title, ok := detail["title"].(string); ok {
		ep.Summary = title
	}
	ep.Parameters = append(ep.Parameters, parseYApiParams(detail)...)
	if body, ct := parseYApiReqBody(detail); body != nil {
		ep.RequestBody = body
		ep.RequestContentType = ct
	}
	ep.Responses = parseYApiResBody(detail)
	return &ep, nil
}

func parseYApiParams(detail map[string]any) []ir.Parameter {
	var out []ir.Parameter
	appendParams := func(arr any, in string) {
		items, _ := arr.([]any)
		for _, it := range items {
			pm, _ := it.(map[string]any)
			if pm == nil {
				continue
			}
			name, _ := pm["name"].(string)
			if name == "" {
				continue
			}
			req := false
			switch v := pm["required"].(type) {
			case string:
				req = v == "1" || strings.EqualFold(v, "true")
			case bool:
				req = v
			}
			desc, _ := pm["desc"].(string)
			p := ir.Parameter{Name: name, In: in, Required: req, Description: desc, Schema: &ir.Schema{Type: "string"}}
			if in == "path" {
				p.Required = true
				p.Schema = &ir.Schema{Type: "string"}
			}
			out = append(out, p)
		}
	}
	appendParams(detail["req_params"], "path")
	appendParams(detail["req_query"], "query")
	appendParams(detail["req_headers"], "header")
	return out
}

func parseYApiReqBody(detail map[string]any) (*ir.Schema, string) {
	bodyType, _ := detail["req_body_type"].(string)
	switch bodyType {
	case "json":
		raw, _ := detail["req_body_other"].(string)
		isSchema := false
		if v, ok := detail["req_body_is_json_schema"].(bool); ok {
			isSchema = v
		}
		if v, ok := detail["req_body_is_json_schema"].(string); ok {
			isSchema = v == "true" || v == "1"
		}
		sch, err := jsoninfer.TryInfer([]byte(raw), isSchema)
		if err != nil || sch == nil {
			return nil, ""
		}
		return sch, "application/json"
	case "form":
		forms, _ := detail["req_body_form"].([]any)
		props := map[string]*ir.Schema{}
		for _, it := range forms {
			pm, _ := it.(map[string]any)
			name, _ := pm["name"].(string)
			if name == "" {
				continue
			}
			t, _ := pm["type"].(string)
			sch := &ir.Schema{Type: "string"}
			if t == "file" {
				sch.Format = "binary"
			}
			props[name] = sch
		}
		if len(props) == 0 {
			return nil, ""
		}
		return &ir.Schema{Type: "object", Properties: props}, "multipart/form-data"
	default:
		return nil, ""
	}
}

func parseYApiResBody(detail map[string]any) map[string]*ir.Schema {
	raw, _ := detail["res_body"].(string)
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	isSchema := false
	if v, ok := detail["res_body_is_json_schema"].(bool); ok {
		isSchema = v
	}
	if v, ok := detail["res_body_is_json_schema"].(string); ok {
		isSchema = v == "true" || v == "1"
	}
	sch, err := jsoninfer.TryInfer([]byte(raw), isSchema)
	if err != nil || sch == nil {
		return nil
	}
	return map[string]*ir.Schema{"200": sch}
}

func injectCatTags(patch []byte, cat string) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(patch, &doc); err != nil {
		return nil, err
	}
	paths, _ := doc["paths"].(map[string]any)
	for _, pi := range paths {
		pItem, _ := pi.(map[string]any)
		for method, oi := range pItem {
			if !isHTTP(strings.ToUpper(method)) {
				continue
			}
			op, _ := oi.(map[string]any)
			if op == nil {
				continue
			}
			op["tags"] = []any{cat}
		}
	}
	return json.Marshal(doc)
}

func isHTTP(m string) bool {
	switch m {
	case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

// EndpointTemplateKey returns diff template key for matching.
func EndpointTemplateKey(ep ir.Endpoint) string {
	return strings.ToUpper(ep.Method) + " " + diff.TemplatePath(ep.Path)
}

var _ adapter.SyncAdapter = (*Client)(nil)