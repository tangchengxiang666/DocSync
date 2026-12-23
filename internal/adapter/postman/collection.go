package postman

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter"
	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/adapter/cache"
	"github.com/tangchengxiang666/DocSync/internal/adapter/httputil"
	"github.com/tangchengxiang666/DocSync/internal/adapter/jsoninfer"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

const defaultPostmanAPI = "https://api.getpostman.com"

// Client loads Postman Collection v2.1 locally or via Postman API.
type Client struct {
	Collection string
	APIKey     string
	BaseURL    string
	Workspace  string
	HTTPClient *http.Client
	CacheTTL   time.Duration
	localPath  string
	remoteUID  string
}

// IsLocalCollectionPath reports whether collection refers to a local JSON file.
func IsLocalCollectionPath(collection, baseDir string) bool {
	s := strings.TrimSpace(collection)
	if s == "" {
		return false
	}
	if strings.HasSuffix(strings.ToLower(s), ".json") {
		return true
	}
	if strings.ContainsAny(s, `/\`) {
		return true
	}
	p := s
	if baseDir != "" && !filepath.IsAbs(p) {
		p = filepath.Join(baseDir, p)
	}
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		return true
	}
	return false
}

func (c *Client) normalized() (*Client, error) {
	out := *c
	if out.BaseURL == "" {
		out.BaseURL = defaultPostmanAPI
	}
	out.BaseURL = strings.TrimRight(out.BaseURL, "/")
	if out.APIKey == "" {
		out.APIKey = os.Getenv("POSTMAN_API_KEY")
	}
	if out.HTTPClient == nil {
		out.HTTPClient = &http.Client{Timeout: httputil.DefaultTimeout}
	}
	if IsLocalCollectionPath(out.Collection, "") {
		p := out.Collection
		if !filepath.IsAbs(p) {
			if wd, err := os.Getwd(); err == nil {
				p = filepath.Clean(filepath.Join(wd, p))
			}
		}
		out.localPath = p
	} else {
		out.remoteUID = strings.TrimSpace(out.Collection)
		if out.remoteUID == "" {
			return nil, fmt.Errorf("postman collection uid or local .json path is required")
		}
		if out.APIKey == "" {
			return nil, fmt.Errorf("postman api key is required for remote collection (POSTMAN_API_KEY)")
		}
	}
	return &out, nil
}

func (c *Client) Load() (*ir.Contract, error) {
	nc, err := c.normalized()
	if err != nil {
		return nil, err
	}
	raw, err := nc.loadRawCollection()
	if err != nil {
		return nil, err
	}
	return parseCollectionJSON(raw)
}

func (c *Client) loadRawCollection() ([]byte, error) {
	if c.localPath != "" {
		return os.ReadFile(c.localPath)
	}
	key := fmt.Sprintf("%s|%s", c.BaseURL, c.remoteUID)
	if data, ok := cache.Load("postman", key, c.CacheTTL); ok {
		return data, nil
	}
	url := fmt.Sprintf("%s/collections/%s", c.BaseURL, c.remoteUID)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", c.APIKey)
	hc := &httputil.Client{HTTP: c.HTTPClient}
	data, err := hc.DoRequest(context.Background(), req, c.APIKey)
	if err != nil {
		return nil, err
	}
	root, err := unwrapCollection(data)
	if err != nil {
		return nil, err
	}
	if c.CacheTTL > 0 {
		cache.Save("postman", key, root)
	}
	return root, nil
}

func (c *Client) Sync(ctx context.Context, patchOAS []byte, opts adapter.SyncOptions) (*adapter.SyncResult, error) {
	nc, err := c.normalized()
	if err != nil {
		return nil, err
	}
	raw, err := nc.loadRawCollection()
	if err != nil {
		return nil, err
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	updated, count, err := mergePatchIntoCollection(root, patchOAS, opts.TargetFolderPath)
	if err != nil {
		return nil, err
	}
	if opts.DryRun {
		return &adapter.SyncResult{Preview: true, Updated: count}, nil
	}
	out, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		return nil, err
	}
	if nc.localPath != "" {
		if err := atomicWrite(nc.localPath, out); err != nil {
			return nil, err
		}
		return &adapter.SyncResult{Updated: count}, nil
	}
	putURL := fmt.Sprintf("%s/collections/%s", nc.BaseURL, nc.remoteUID)
	payload := map[string]any{"collection": json.RawMessage(out)}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, putURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", nc.APIKey)
	req.Header.Set("Content-Type", "application/json")
	hc := &httputil.Client{HTTP: nc.HTTPClient}
	if _, err := hc.DoRequest(ctx, req, nc.APIKey); err != nil {
		return nil, err
	}
	cache.Invalidate("postman", fmt.Sprintf("%s|%s", nc.BaseURL, nc.remoteUID))
	return &adapter.SyncResult{Updated: count}, nil
}

func unwrapCollection(data []byte) ([]byte, error) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	if coll, ok := root["collection"].(map[string]any); ok {
		return json.Marshal(coll)
	}
	return data, nil
}

func parseCollectionJSON(raw []byte) (*ir.Contract, error) {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	var eps []ir.Endpoint
	walkItems(root["item"], func(it map[string]any) {
		if ep := itemRequest(it); ep != nil {
			eps = append(eps, *ep)
		}
	})
	return &ir.Contract{Endpoints: eps}, nil
}

func walkItems(items any, leaf func(map[string]any)) {
	arr, ok := items.([]any)
	if !ok {
		return
	}
	for _, it := range arr {
		m, _ := it.(map[string]any)
		if m == nil {
			continue
		}
		if sub, ok := m["item"].([]any); ok {
			walkItems(sub, leaf)
			continue
		}
		leaf(m)
	}
}

func itemRequest(it map[string]any) *ir.Endpoint {
	reqM, _ := it["request"].(map[string]any)
	if reqM == nil {
		return nil
	}
	method, _ := reqM["method"].(string)
	if method == "" {
		return nil
	}
	path, params := parsePostmanURL(reqM)
	if path == "" {
		return nil
	}
	ep := ir.Endpoint{Method: strings.ToUpper(method), Path: ir.NormalizeHTTPPath(path), Parameters: params}
	if name, ok := it["name"].(string); ok {
		ep.Summary = name
	}
	if body, ct := parsePostmanBody(reqM); body != nil {
		ep.RequestBody = body
		ep.RequestContentType = ct
	}
	if responses, ok := it["response"].([]any); ok {
		ep.Responses = parseSavedResponses(responses)
	}
	return &ep
}

func parsePostmanURL(reqM map[string]any) (path string, params []ir.Parameter) {
	urlField := reqM["url"]
	switch u := urlField.(type) {
	case string:
		path = normalizePostmanPath(u)
	case map[string]any:
		if pth, ok := u["path"].([]any); ok && len(pth) > 0 {
			var segs []string
			for _, seg := range pth {
				segs = append(segs, fmt.Sprint(seg))
			}
			path = normalizePathSegments(segs)
		}
		if path == "" {
			raw, _ := u["raw"].(string)
			path = normalizePostmanPath(raw)
		}
		for _, q := range asMapSlice(u["query"]) {
			if paramDisabled(q) {
				continue
			}
			name, _ := q["key"].(string)
			if name != "" {
				params = append(params, ir.Parameter{Name: name, In: "query", Schema: &ir.Schema{Type: "string"}})
			}
		}
		for _, v := range asMapSlice(u["variable"]) {
			if paramDisabled(v) {
				continue
			}
			name, _ := v["key"].(string)
			if name != "" {
				params = append(params, ir.Parameter{Name: name, In: "path", Required: true, Schema: &ir.Schema{Type: "string"}})
			}
		}
	}
	for _, hm := range asMapSlice(reqM["header"]) {
		if paramDisabled(hm) {
			continue
		}
		name, _ := hm["key"].(string)
		if name != "" {
			params = append(params, ir.Parameter{Name: name, In: "header", Schema: &ir.Schema{Type: "string"}})
		}
	}
	return path, params
}

func parsePostmanBody(reqM map[string]any) (*ir.Schema, string) {
	bodyM, _ := reqM["body"].(map[string]any)
	if bodyM == nil {
		return nil, ""
	}
	mode, _ := bodyM["mode"].(string)
	switch mode {
	case "raw":
		raw, _ := bodyM["raw"].(string)
		sch, err := jsoninfer.FromJSONExample([]byte(raw))
		if err != nil || sch == nil {
			return nil, ""
		}
		return sch, "application/json"
	case "urlencoded":
		props := map[string]*ir.Schema{}
		for _, it := range asMapSlice(bodyM["urlencoded"]) {
			if paramDisabled(it) {
				continue
			}
			if k, _ := it["key"].(string); k != "" {
				props[k] = &ir.Schema{Type: "string"}
			}
		}
		return &ir.Schema{Type: "object", Properties: props}, "application/x-www-form-urlencoded"
	case "formdata":
		props := map[string]*ir.Schema{}
		for _, it := range asMapSlice(bodyM["formdata"]) {
			if paramDisabled(it) {
				continue
			}
			k, _ := it["key"].(string)
			if k == "" {
				continue
			}
			if t, _ := it["type"].(string); t == "file" {
				props[k] = &ir.Schema{Type: "string", Format: "binary"}
			} else {
				props[k] = &ir.Schema{Type: "string"}
			}
		}
		return &ir.Schema{Type: "object", Properties: props}, "multipart/form-data"
	}
	return nil, ""
}

func parseSavedResponses(responses []any) map[string]*ir.Schema {
	var schemas []*ir.Schema
	for _, ri := range responses {
		rm, _ := ri.(map[string]any)
		if rm == nil {
			continue
		}
		body, _ := rm["body"].(string)
		if strings.TrimSpace(body) == "" {
			continue
		}
		if sch, err := jsoninfer.FromJSONExample([]byte(body)); err == nil && sch != nil {
			schemas = append(schemas, sch)
		}
	}
	if len(schemas) == 0 {
		return nil
	}
	return map[string]*ir.Schema{"200": jsoninfer.MergeSchemas(schemas...)}
}

var reColonParam = regexp.MustCompile(`:([A-Za-z_][A-Za-z0-9_]*)`)

func normalizePostmanPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimPrefix(strings.TrimPrefix(s, "{{baseUrl}}"), "{{baseurl}}")
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		rest := s[strings.Index(s, "://")+3:]
		if slash := strings.Index(rest, "/"); slash >= 0 {
			s = rest[slash:]
		} else {
			s = "/"
		}
	} else if strings.HasPrefix(s, "{{") {
		if slash := strings.Index(s, "/"); slash >= 0 {
			s = s[slash:]
		}
	}
	return normalizePathSegments(strings.Split(strings.Trim(s, "/"), "/"))
}

func normalizePathSegments(segs []string) string {
	if len(segs) == 0 || (len(segs) == 1 && segs[0] == "") {
		return "/"
	}
	var out []string
	for _, seg := range segs {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		seg = reColonParam.ReplaceAllString(seg, "{$1}")
		seg = strings.NewReplacer("{{id}}", "{id}", "{{ID}}", "{id}").Replace(seg)
		for strings.Contains(seg, "{{") {
			start := strings.Index(seg, "{{")
			end := strings.Index(seg[start:], "}}")
			if end < 0 {
				break
			}
			inner := strings.TrimSpace(seg[start+2 : start+end])
			seg = seg[:start] + "{" + inner + "}" + seg[start+end+2:]
		}
		out = append(out, seg)
	}
	if len(out) == 0 {
		return "/"
	}
	return ir.NormalizeHTTPPath("/" + strings.Join(out, "/"))
}

func paramDisabled(m map[string]any) bool {
	v, ok := m["disabled"].(bool)
	return ok && v
}

func asMapSlice(v any) []map[string]any {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []map[string]any
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func mergePatchIntoCollection(root map[string]any, patch []byte, folderPath string) (map[string]any, int, error) {
	contract, err := openapi.LoadBytes(patch, true)
	if err != nil {
		return nil, 0, err
	}
	var oas map[string]any
	if err := json.Unmarshal(patch, &oas); err != nil {
		return nil, 0, err
	}
	paths, _ := oas["paths"].(map[string]any)
	if paths == nil {
		return root, 0, nil
	}
	items, _ := root["item"].([]any)
	if items == nil {
		items = []any{}
	}
	count := 0
	for pth, pi := range paths {
		pItem, _ := pi.(map[string]any)
		for method := range pItem {
			m := strings.ToUpper(method)
			if !isHTTPMethod(m) {
				continue
			}
			tmpl := diff.TemplatePath(ir.NormalizeHTTPPath(pth))
			ep := matchPatchEndpoint(contract, m, tmpl)
			if mergeOpInTree(&items, m, tmpl, ep, pth) {
				root["item"] = items
				count++
				continue
			}
			newItem := buildPostmanItem(m, pth, ep)
			if folderPath != "" {
				leaf := ensureFolderItems(root, folderPath)
				leaf = append(leaf, newItem)
				setFolderLeaf(root, folderPath, leaf)
				items, _ = root["item"].([]any)
			} else {
				items = append(items, newItem)
				root["item"] = items
			}
			count++
		}
	}
	return root, count, nil
}

func matchPatchEndpoint(contract *ir.Contract, method, tmpl string) *ir.Endpoint {
	if contract == nil {
		return nil
	}
	for i := range contract.Endpoints {
		ep := &contract.Endpoints[i]
		if strings.EqualFold(ep.Method, method) && diff.TemplatePath(ep.Path) == tmpl {
			return ep
		}
	}
	return nil
}

func setFolderLeaf(root map[string]any, folderPath string, leaf []any) {
	items, _ := root["item"].([]any)
	parts := splitFolderParts(folderPath)
	if setLeafInTree(items, parts, leaf) {
		root["item"] = items
	}
}

func splitFolderParts(folderPath string) []string {
	parts := strings.Split(folderPath, "/")
	var clean []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			clean = append(clean, p)
		}
	}
	return clean
}

func setLeafInTree(items []any, parts []string, leaf []any) bool {
	if len(parts) == 0 {
		return false
	}
	part := parts[0]
	for i, it := range items {
		m, _ := it.(map[string]any)
		if m == nil {
			continue
		}
		if name, _ := m["name"].(string); name != part {
			continue
		}
		if len(parts) == 1 {
			m["item"] = leaf
			items[i] = m
			return true
		}
		sub, _ := m["item"].([]any)
		if setLeafInTree(sub, parts[1:], leaf) {
			m["item"] = sub
			items[i] = m
			return true
		}
	}
	return false
}

func mergeOpInTree(items *[]any, method, tmpl string, ep *ir.Endpoint, path string) bool {
	for i, it := range *items {
		m, _ := it.(map[string]any)
		if m == nil {
			continue
		}
		if sub, ok := m["item"].([]any); ok {
			if mergeOpInTree(&sub, method, tmpl, ep, path) {
				m["item"] = sub
				(*items)[i] = m
				return true
			}
			continue
		}
		reqM, _ := m["request"].(map[string]any)
		if reqM == nil {
			continue
		}
		rm, _ := reqM["method"].(string)
		p, _ := parsePostmanURL(reqM)
		curTmpl := diff.TemplatePath(ir.NormalizeHTTPPath(p))
		if strings.EqualFold(rm, method) && curTmpl == tmpl {
			applyIREndpoint(reqM, ep, path)
			writeResponseExample(m, ep)
			if ep != nil && ep.Summary != "" {
				m["name"] = ep.Summary
			}
			m["request"] = reqM
			(*items)[i] = m
			return true
		}
	}
	return false
}

func buildPostmanItem(method, path string, ep *ir.Endpoint) map[string]any {
	req := map[string]any{"method": method}
	applyIREndpoint(req, ep, path)
	name := method + " " + path
	if ep != nil && ep.Summary != "" {
		name = ep.Summary
	}
	item := map[string]any{"name": name, "request": req}
	writeResponseExample(item, ep)
	return item
}

func applyIREndpoint(req map[string]any, ep *ir.Endpoint, path string) {
	mergeURLPreservingHost(req, path, ep)
	if ep != nil {
		mergeHeaderParams(req, ep)
	}
	writeRequestBody(req, ep)
}

func mergeURLPreservingHost(req map[string]any, path string, ep *ir.Endpoint) {
	normPath := ir.NormalizeHTTPPath(path)
	pathArr := postmanPathSegments(normPath)
	switch u := req["url"].(type) {
	case map[string]any:
		cp := map[string]any{}
		for k, v := range u {
			cp[k] = v
		}
		cp["path"] = pathArr
		if ep != nil {
			cp["query"] = mergeURLParamSlice(cp["query"], ep, "query")
			cp["variable"] = mergeURLParamSlice(cp["variable"], ep, "path")
		}
		req["url"] = cp
	case string:
		prefix := postmanStringURLPrefix(u)
		if ep != nil {
			req["url"] = map[string]any{
				"raw":      postmanJoinRawURL(prefix, normPath),
				"path":     pathArr,
				"query":    mergeURLParamSlice(nil, ep, "query"),
				"variable": mergeURLParamSlice(nil, ep, "path"),
			}
		} else if prefix != "" {
			req["url"] = postmanJoinRawURL(prefix, normPath)
		} else {
			req["url"] = normPath
		}
	default:
		if ep != nil {
			req["url"] = map[string]any{
				"raw": normPath, "path": pathArr,
				"query": mergeURLParamSlice(nil, ep, "query"), "variable": mergeURLParamSlice(nil, ep, "path"),
			}
		} else {
			req["url"] = normPath
		}
	}
}

func postmanPathSegments(normPath string) []any {
	trimmed := strings.Trim(normPath, "/")
	if trimmed == "" {
		return nil
	}
	var pathArr []any
	for _, s := range strings.Split(trimmed, "/") {
		if s != "" {
			pathArr = append(pathArr, s)
		}
	}
	return pathArr
}

func postmanStringURLPrefix(raw string) string {
	if idx := strings.Index(raw, "/"); idx >= 0 {
		return raw[:idx]
	}
	return ""
}

func postmanJoinRawURL(prefix, normPath string) string {
	if prefix == "" {
		return normPath
	}
	if normPath == "" || normPath == "/" {
		return prefix
	}
	if strings.HasPrefix(normPath, "/") {
		return prefix + normPath
	}
	return prefix + "/" + normPath
}

func mergeURLParamSlice(existing any, ep *ir.Endpoint, in string) []any {
	prev := map[string]map[string]any{}
	for _, row := range asMapSlice(existing) {
		if k, _ := row["key"].(string); k != "" {
			prev[k] = row
		}
	}
	var out []any
	for _, p := range ep.Parameters {
		if p.In != in {
			continue
		}
		if row, ok := prev[p.Name]; ok {
			out = append(out, row)
			delete(prev, p.Name)
			continue
		}
		out = append(out, map[string]any{"key": p.Name, "value": ""})
	}
	for _, row := range prev {
		out = append(out, row)
	}
	return out
}

func mergeHeaderParams(req map[string]any, ep *ir.Endpoint) {
	headers := asMapSlice(req["header"])
	byKey := map[string]map[string]any{}
	for _, h := range headers {
		if k, _ := h["key"].(string); k != "" {
			byKey[k] = h
		}
	}
	var merged []any
	for _, p := range ep.Parameters {
		if p.In != "header" {
			continue
		}
		if h, ok := byKey[p.Name]; ok {
			merged = append(merged, h)
			delete(byKey, p.Name)
			continue
		}
		merged = append(merged, map[string]any{"key": p.Name, "value": ""})
	}
	for _, h := range byKey {
		merged = append(merged, h)
	}
	req["header"] = merged
}

func writeRequestBody(req map[string]any, ep *ir.Endpoint) {
	if ep == nil || ep.RequestBody == nil {
		return
	}
	switch ep.RequestContentType {
	case "multipart/form-data":
		var rows []any
		for k, sch := range ep.RequestBody.Properties {
			t := "text"
			if sch != nil && sch.Format == "binary" {
				t = "file"
			}
			rows = append(rows, map[string]any{"key": k, "type": t, "value": ""})
		}
		req["body"] = map[string]any{"mode": "formdata", "formdata": rows}
	case "application/x-www-form-urlencoded":
		var rows []any
		for k := range ep.RequestBody.Properties {
			rows = append(rows, map[string]any{"key": k, "value": ""})
		}
		req["body"] = map[string]any{"mode": "urlencoded", "urlencoded": rows}
	default:
		b, err := jsoninfer.ToJSONExample(ep.RequestBody)
		if err != nil || len(b) == 0 {
			return
		}
		req["body"] = map[string]any{"mode": "raw", "raw": string(b)}
	}
}

func writeResponseExample(item map[string]any, ep *ir.Endpoint) {
	if ep == nil || ep.Responses == nil || ep.Responses["200"] == nil {
		return
	}
	b, err := jsoninfer.ToJSONExample(ep.Responses["200"])
	if err != nil || len(b) == 0 {
		return
	}
	item["response"] = []any{map[string]any{
		"name": "200", "status": "OK", "code": 200, "body": string(b),
	}}
}

func ensureFolderItems(root map[string]any, folderPath string) []any {
	items, _ := root["item"].([]any)
	if items == nil {
		items = []any{}
	}
	clean := splitFolderParts(folderPath)
	updated, leaf := folderNavigate(items, clean)
	root["item"] = updated
	return leaf
}

func folderNavigate(items []any, parts []string) ([]any, []any) {
	if len(parts) == 0 {
		return items, items
	}
	part := parts[0]
	for i, it := range items {
		m, _ := it.(map[string]any)
		if m == nil || m["item"] == nil {
			continue
		}
		if name, _ := m["name"].(string); name == part {
			sub, _ := m["item"].([]any)
			newSub, leaf := folderNavigate(sub, parts[1:])
			m["item"] = newSub
			items[i] = m
			return items, leaf
		}
	}
	folder := map[string]any{"name": part, "item": []any{}}
	items = append(items, folder)
	sub := folder["item"].([]any)
	newSub, leaf := folderNavigate(sub, parts[1:])
	folder["item"] = newSub
	items[len(items)-1] = folder
	return items, leaf
}

func isHTTPMethod(m string) bool {
	switch m {
	case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "postman-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

var _ adapter.SyncAdapter = (*Client)(nil)