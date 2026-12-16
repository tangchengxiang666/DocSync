package diff

import (
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestCompareWithOptions_CheckDescriptions(t *testing.T) {
	code := &ir.Contract{
		Endpoints: []ir.Endpoint{{
			Method:  "POST",
			Path:    "/users",
			Summary: "创建用户（新版）",
			Parameters: []ir.Parameter{{
				Name:        "tenantId",
				In:          "query",
				Schema:      &ir.Schema{Type: "string"},
				Description: "租户编号",
			}},
			Responses: map[string]*ir.Schema{
				"200": {
					Type: "object",
					Properties: map[string]*ir.Schema{
						"id":       {Type: "integer", Description: "用户主键 ID"},
						"nickname": {Type: "string", Description: ""},
					},
				},
			},
		}},
	}

	doc := &ir.Contract{
		Endpoints: []ir.Endpoint{{
			Method:  "POST",
			Path:    "/users",
			Summary: "创建用户",
			Parameters: []ir.Parameter{{
				Name:        "tenantId",
				In:          "query",
				Schema:      &ir.Schema{Type: "string"},
				Description: "租户 ID",
			}},
			Responses: map[string]*ir.Schema{
				"200": {
					Type: "object",
					Properties: map[string]*ir.Schema{
						"id":       {Type: "integer", Description: "旧说明"},
						"nickname": {Type: "string", Description: "文档里手写的昵称说明"},
					},
				},
			},
		}},
	}

	// Default: description changes must NOT be reported.
	repOff := CompareWithOptions(code, doc, CompareOptions{CheckDescriptions: false})
	if repOff.DriftedEndpoints != 0 {
		t.Fatalf("expected 0 drifted endpoints when CheckDescriptions=false, got %d (%+v)", repOff.DriftedEndpoints, repOff.Endpoints)
	}

	// Enabled: summary, query param, and response field description changes should be reported as WARNING,
	// while empty code description ("nickname") must NOT trigger a false positive.
	repOn := CompareWithOptions(code, doc, CompareOptions{CheckDescriptions: true})
	if repOn.DriftedEndpoints != 1 {
		t.Fatalf("expected 1 drifted endpoint when CheckDescriptions=true, got %d", repOn.DriftedEndpoints)
	}
	if repOn.WarningCount != 1 || repOn.BreakingCount != 0 {
		t.Fatalf("expected warning=1 breaking=0, got warning=%d breaking=%d", repOn.WarningCount, repOn.BreakingCount)
	}
	items := repOn.Endpoints[0].Items
	if len(items) != 3 {
		t.Fatalf("expected 3 description_changed items (summary, query.tenantId, response.200.id), got %d: %+v", len(items), items)
	}
	for _, it := range items {
		if it.ChangeType != ChangeTypeDescriptionChanged {
			t.Errorf("expected ChangeType=%s, got %s", ChangeTypeDescriptionChanged, it.ChangeType)
		}
		if it.Severity != SeverityWarning {
			t.Errorf("expected Severity=%s, got %s", SeverityWarning, it.Severity)
		}
		if it.Path == "response.200.nickname" {
			t.Errorf("empty code description should not trigger drift")
		}
	}
}
