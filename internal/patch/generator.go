package patch

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"gopkg.in/yaml.v3"
)

// Options configures patch generation.
type Options struct {
	Format            string
	Endpoints         []string
	Title             string
	Version           string
	ExistingDoc       *ir.Contract
	FieldDescriptions map[string]string
}

// PatchSummary describes generated patch metadata.
type PatchSummary struct {
	Endpoints           []string
	Count               int
	MissingDescriptions []string
}

// Generate builds a minimal OpenAPI 3.0.3 patch for drifted endpoints.
func Generate(code *ir.Contract, report *diff.Report, opts Options) ([]byte, *PatchSummary, error) {
	if code == nil {
		code = &ir.Contract{}
	}
	if report == nil {
		report = &diff.Report{}
	}
	format := opts.Format
	if format == "" {
		format = "json"
	}
	filter := endpointFilter(opts.Endpoints)

	codeMap := map[string]ir.Endpoint{}
	for _, ep := range code.Endpoints {
		key := endpointKey(ep.Method, ep.Path)
		codeMap[key] = ep
	}

	seen := map[string]bool{}
	var selected []ir.Endpoint
	for _, ed := range report.Endpoints {
		if ed.Severity == diff.SeverityZombie || len(ed.Items) == 0 {
			continue
		}
		key := endpointKey(ed.Method, ed.Path)
		if filter != nil && !filter[key] {
			continue
		}
		if seen[key] {
			continue
		}
		ep, ok := codeMap[key]
		if !ok {
			continue
		}
		seen[key] = true
		selected = append(selected, ep)
	}

	sort.Slice(selected, func(i, j int) bool {
		if selected[i].Path != selected[j].Path {
			return selected[i].Path < selected[j].Path
		}
		return selected[i].Method < selected[j].Method
	})

	title := opts.Title
	if title == "" {
		title = "DocSync Patch"
	}
	version := opts.Version
	if version == "" {
		version = "1.0.0"
	}

	paths := map[string]any{}
	var keys []string
	missingDescs := map[string]bool{}
	for _, ep := range selected {
		ep = enrichEndpoint(ep, findExistingEndpoint(opts.ExistingDoc, ep), opts.FieldDescriptions)
		collectMissingDescriptions(ep, missingDescs)
		key := endpointKey(ep.Method, ep.Path)
		keys = append(keys, key)
		pathItem, ok := paths[ep.Path].(map[string]any)
		if !ok {
			pathItem = map[string]any{}
			paths[ep.Path] = pathItem
		}
		op := map[string]any{}
		if ep.Summary != "" {
			op["summary"] = ep.Summary
		}
		if len(ep.Parameters) > 0 {
			op["parameters"] = paramsToOAS(ep.Parameters)
		}
		if ep.RequestBody != nil {
			op["requestBody"] = map[string]any{
				"required": true,
				"content": map[string]any{
					"application/json": map[string]any{"schema": schemaToOAS(ep.RequestBody, nil)},
				},
			}
		}
		resp := map[string]any{}
		for code, sch := range ep.Responses {
			if sch == nil {
				continue
			}
			resp[code] = map[string]any{
				"description": "OK",
				"content": map[string]any{
					"application/json": map[string]any{"schema": schemaToOAS(sch, nil)},
				},
			}
		}
		if len(resp) == 0 {
			resp["200"] = map[string]any{"description": "OK"}
		}
		op["responses"] = resp
		pathItem[strings.ToLower(ep.Method)] = op
	}

	doc := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":   title,
			"version": version,
		},
		"paths": paths,
	}

	var out []byte
	var err error
	switch format {
	case "json":
		out, err = json.MarshalIndent(doc, "", "  ")
	case "yaml", "yml":
		out, err = yaml.Marshal(doc)
	default:
		return nil, nil, fmt.Errorf("unknown format %q", format)
	}
	if err != nil {
		return nil, nil, err
	}
	sum := &PatchSummary{
		Endpoints:           keys,
		Count:               len(keys),
		MissingDescriptions: sortedMapKeys(missingDescs),
	}
	return out, sum, nil
}

func endpointKey(method, path string) string {
	return strings.ToUpper(method) + " " + ir.NormalizeHTTPPath(path)
}

func endpointFilter(endpoints []string) map[string]bool {
	if len(endpoints) == 0 {
		return nil
	}
	m := map[string]bool{}
	for _, e := range endpoints {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		parts := strings.Fields(e)
		if len(parts) < 2 {
			m[e] = true
			continue
		}
		m[endpointKey(parts[0], strings.Join(parts[1:], " "))] = true
	}
	return m
}

func paramsToOAS(params []ir.Parameter) []any {
	var out []any
	for _, p := range params {
		pm := map[string]any{
			"name":     p.Name,
			"in":       p.In,
			"required": p.Required,
		}
		if p.Description != "" {
			pm["description"] = p.Description
		}
		if p.Schema != nil {
			pm["schema"] = schemaToOAS(p.Schema, nil)
		} else {
			pm["schema"] = map[string]any{"type": "string"}
		}
		out = append(out, pm)
	}
	return out
}

func schemaToOAS(s *ir.Schema, visited map[*ir.Schema]bool) map[string]any {
	if visited == nil {
		visited = map[*ir.Schema]bool{}
	}
	if s == nil {
		return map[string]any{"type": "object"}
	}
	if visited[s] {
		return map[string]any{"type": "object"}
	}
	visited[s] = true
	defer delete(visited, s)

	if s.Type == "any" {
		return map[string]any{}
	}

	m := map[string]any{}
	if s.Type != "" {
		m["type"] = s.Type
	}
	if s.Format != "" {
		m["format"] = s.Format
	}
	if s.Description != "" {
		m["description"] = s.Description
		if !strings.Contains(s.Description, "\n") && len([]rune(s.Description)) <= 24 {
			m["title"] = s.Description
		}
	}
	if s.Nullable {
		m["nullable"] = true
	}
	if s.Type == "array" {
		m["type"] = "array"
		if s.Items != nil {
			m["items"] = schemaToOAS(s.Items, visited)
		} else {
			m["items"] = map[string]any{}
		}
	}
	if len(s.Properties) > 0 {
		m["type"] = "object"
		props := map[string]any{}
		var required []string
		for name, child := range s.Properties {
			props[name] = schemaToOAS(child, visited)
			if child != nil && child.Required {
				required = append(required, name)
			}
		}
		m["properties"] = props
		if len(required) > 0 {
			sort.Strings(required)
			req := make([]any, len(required))
			for i, r := range required {
				req[i] = r
			}
			m["required"] = req
		}
	}
	if len(m) == 0 {
		return map[string]any{}
	}
	return m
}