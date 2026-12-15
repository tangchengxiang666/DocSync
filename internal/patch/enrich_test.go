package patch

import (
	"encoding/json"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestEnrichPreservesExistingDocAndAppliesAIFieldDescriptions(t *testing.T) {
	code := &ir.Contract{
		Endpoints: []ir.Endpoint{
			{
				Method: "POST",
				Path:   "/social/comment/add-comment",
				RequestBody: &ir.Schema{
					Type: "object",
					Properties: map[string]*ir.Schema{
						"commentId": {Type: "integer", Format: "int64"},                       // no desc -> filled by existing doc
						"content":   {Type: "string", Description: "代码里的评论说明"},        // code wins
						"longitude": {Type: "number"},                                         // no desc in code or doc -> filled by AI overrides
						"media":     {Type: "array", Items: &ir.Schema{Type: "integer"}},      // still missing -> reported in MissingDescriptions
					},
				},
			},
		},
	}
	existing := &ir.Contract{
		Endpoints: []ir.Endpoint{
			{
				Method:  "POST",
				Path:    "/social/comment/add-comment",
				Summary: "新增评论（Apifox 原标题）",
				RequestBody: &ir.Schema{
					Type: "object",
					Properties: map[string]*ir.Schema{
						"commentId": {Type: "integer", Description: "评论ID（原文档保留）"},
						"content":   {Type: "string", Description: "旧文档说明"},
					},
				},
			},
		},
	}

	rep := diff.Compare(code, existing)
	raw, sum, err := Generate(code, rep, Options{
		Format:      "json",
		ExistingDoc: existing,
		FieldDescriptions: map[string]string{
			"longitude": "经度坐标",
		},
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	op := doc["paths"].(map[string]any)["/social/comment/add-comment"].(map[string]any)["post"].(map[string]any)
	if op["summary"] != "新增评论（Apifox 原标题）" {
		t.Fatalf("expected inherited summary, got %v", op["summary"])
	}
	props := op["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["properties"].(map[string]any)

	if props["commentId"].(map[string]any)["description"] != "评论ID（原文档保留）" {
		t.Fatalf("expected preserved existing doc description, got %+v", props["commentId"])
	}
	if props["content"].(map[string]any)["description"] != "代码里的评论说明" {
		t.Fatalf("expected code description to win, got %+v", props["content"])
	}
	if props["longitude"].(map[string]any)["description"] != "经度坐标" || props["longitude"].(map[string]any)["title"] != "经度坐标" {
		t.Fatalf("expected AI field_descriptions + title, got %+v", props["longitude"])
	}
	if len(sum.MissingDescriptions) != 1 || sum.MissingDescriptions[0] != "requestBody.media" {
		t.Fatalf("expected only requestBody.media missing, got %v", sum.MissingDescriptions)
	}
}
