package mcp

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/adapter/jsoninfer"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/patch"
	"github.com/tangchengxiang666/DocSync/internal/runner"
)

const (
	defaultPageSize = 20
	maxPageSize     = 100
)

type endpointInfo struct {
	Name       string `json:"name"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	Summary    string `json:"summary,omitempty"`
	Controller string `json:"controller,omitempty"`
	MethodName string `json:"methodName,omitempty"`
	SourceFile string `json:"sourceFile"`
	Line       int    `json:"line"`
}

type endpointPage struct {
	Total     int            `json:"total"`
	Page      int            `json:"page"`
	PageSize  int            `json:"pageSize"`
	HasMore   bool           `json:"hasMore"`
	Endpoints []endpointInfo `json:"endpoints"`
}

type endpointDetail struct {
	endpointInfo
	Parameters  []any                     `json:"parameters"`
	RequestBody *bodyDetail               `json:"requestBody,omitempty"`
	Responses   map[string]map[string]any `json:"responses"`
	Examples    endpointExamples          `json:"examples"`
}

type bodyDetail struct {
	ContentType string         `json:"contentType"`
	Required    *bool          `json:"required,omitempty"`
	Schema      map[string]any `json:"schema"`
}

type endpointExamples struct {
	Parameters  map[string]map[string]any `json:"parameters"`
	RequestBody any                       `json:"requestBody,omitempty"`
	Responses   map[string]any            `json:"responses"`
}

func queryEndpoints(name string, args readToolArgs) (*toolResult, error) {
	args.Method = strings.ToUpper(strings.TrimSpace(args.Method))
	switch args.Method {
	case "", "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS", "TRACE", "CONNECT", "ALL":
	default:
		return nil, fmt.Errorf("unsupported HTTP method %q", args.Method)
	}
	if args.Page < 1 || args.PageSize < 1 || args.PageSize > maxPageSize {
		return nil, fmt.Errorf("page must be positive and page_size must be between 1 and %d", maxPageSize)
	}
	if name == "get_api_detail" {
		args.Path = strings.TrimSpace(args.Path)
		if !strings.HasPrefix(args.Path, "/") || strings.ContainsAny(args.Path, "?#") {
			return nil, fmt.Errorf("path must start with / and contain no query string or fragment")
		}
		args.Path = ir.NormalizeHTTPPath(args.Path)
	}
	contract, _, err := runner.ParseCode(runner.ScanOptions{
		Src: args.Src, Lang: args.Lang, Files: args.Files,
	})
	if err != nil {
		return nil, err
	}
	if name == "list_api_endpoints" {
		return jsonResult(listEndpoints(contract.Endpoints, args))
	}
	ep, err := findEndpoint(contract.Endpoints, args.Method, args.Path)
	if err != nil {
		return nil, err
	}
	return jsonResult(describeEndpoint(*ep))
}

func summarizeEndpoint(ep ir.Endpoint) endpointInfo {
	return endpointInfo{
		Name:   cmp.Or(ep.Summary, ep.MethodName, runner.EndpointKey(ep)),
		Method: ep.Method, Path: ep.Path, Summary: ep.Summary, Controller: ep.Controller,
		MethodName: ep.MethodName, SourceFile: filepath.ToSlash(ep.SourceFile), Line: ep.Line,
	}
}

func listEndpoints(endpoints []ir.Endpoint, args readToolArgs) endpointPage {
	keyword := strings.ToLower(strings.TrimSpace(args.Keyword))
	matched := make([]endpointInfo, 0)
	for _, ep := range endpoints {
		if args.Method != "" && ep.Method != args.Method && ep.Method != "ALL" {
			continue
		}
		info := summarizeEndpoint(ep)
		if keyword != "" && !slices.ContainsFunc([]string{info.Path, info.Summary, info.Controller, info.MethodName, filepath.Base(info.SourceFile)}, func(s string) bool {
			return strings.Contains(strings.ToLower(s), keyword)
		}) {
			continue
		}
		matched = append(matched, info)
	}
	slices.SortFunc(matched, func(a, b endpointInfo) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), strings.Compare(a.Method, b.Method),
			strings.Compare(a.SourceFile, b.SourceFile), cmp.Compare(a.Line, b.Line),
			strings.Compare(a.Controller, b.Controller), strings.Compare(a.MethodName, b.MethodName))
	})
	// Check the quotient first so even the largest valid page number cannot overflow.
	start := len(matched)
	if args.Page-1 <= len(matched)/args.PageSize {
		start = (args.Page - 1) * args.PageSize
	}
	end := min(start+args.PageSize, len(matched))
	return endpointPage{
		Total: len(matched), Page: args.Page, PageSize: args.PageSize,
		HasMore: end < len(matched), Endpoints: matched[start:end],
	}
}

// Prefer the declared route, then an equivalent template, then a concrete
// path. Equal matches across modules require a narrower src or files filter.
func findEndpoint(endpoints []ir.Endpoint, method, path string) (*ir.Endpoint, error) {
	var selected *ir.Endpoint
	best, count := 0, 0
	template := diff.TemplatePath(path)
	for i := range endpoints {
		ep := &endpoints[i]
		if ep.Method != method && ep.Method != "ALL" {
			continue
		}
		score := 0
		switch {
		case ep.Path == path:
			score = 3
		case diff.TemplatePath(ep.Path) == template:
			score = 2
		case matchesConcretePath(ep, path):
			score = 1
		default:
			continue
		}
		score *= 2
		if ep.Method == method {
			score++
		}
		if score > best {
			selected, best, count = ep, score, 1
		} else if score == best {
			count++
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("no matching endpoint for %s %s; use list_api_endpoints to check the declared route", method, path)
	}
	if count > 1 {
		return nil, fmt.Errorf("%d routes match %s %s; use the declared path and narrow src or files", count, method, path)
	}
	return selected, nil
}

func matchesConcretePath(ep *ir.Endpoint, path string) bool {
	route := ep.Path
	if !strings.Contains(route, "{") || strings.ContainsAny(path, "{}") {
		return false
	}
	segments, values := strings.Split(route, "/"), strings.Split(path, "/")
	if len(segments) != len(values) {
		return false
	}
	for i, segment := range segments {
		if len(segment) > 2 && strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") && values[i] != "" {
			name := segment[1 : len(segment)-1]
			for _, p := range ep.Parameters {
				if p.In == "path" && p.Name == name && p.Schema != nil && p.Schema.Type == "integer" {
					if _, err := strconv.ParseInt(values[i], 10, 64); err != nil {
						return false
					}
				}
			}
			continue
		}
		if segment != values[i] {
			return false
		}
	}
	return true
}

func describeEndpoint(ep ir.Endpoint) endpointDetail {
	detail := endpointDetail{
		endpointInfo: summarizeEndpoint(ep),
		Parameters:   patch.InlineParameters(ep.Parameters),
		Responses:    map[string]map[string]any{},
		Examples:     endpointExamples{Parameters: map[string]map[string]any{}, Responses: map[string]any{}},
	}
	for _, p := range ep.Parameters {
		params := detail.Examples.Parameters[p.In]
		if params == nil {
			params = map[string]any{}
			detail.Examples.Parameters[p.In] = params
		}
		if p.Schema == nil {
			params[p.Name] = "string"
		} else {
			params[p.Name] = jsoninfer.ExampleValue(p.Schema)
		}
	}
	if ep.RequestBody != nil {
		detail.RequestBody = &bodyDetail{
			ContentType: cmp.Or(ep.RequestContentType, "application/json"),
			Required:    ep.RequestBodyRequired, Schema: patch.InlineSchema(ep.RequestBody),
		}
		detail.Examples.RequestBody = jsoninfer.ExampleValue(ep.RequestBody)
	}
	for status, schema := range ep.Responses {
		if schema != nil {
			detail.Responses[status] = patch.InlineSchema(schema)
			detail.Examples.Responses[status] = jsoninfer.ExampleValue(schema)
		}
	}
	return detail
}
