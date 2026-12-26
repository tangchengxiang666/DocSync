package changelog

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/diff"
)

func TestWebhookErrorsOmitEndpointAndResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "fixture", http.StatusForbidden)
	}))
	defer srv.Close()
	err := PostWebhook(srv.URL+"/fixture?key=fixture", WebhookGeneric, "example", srv.Client())
	if err == nil || !strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "fixture") {
		t.Fatalf("unsafe response error: %v", err)
	}
	if err := PostWebhook("https://example.invalid/%zz?key=fixture", WebhookGeneric, "example", nil); err == nil || strings.Contains(err.Error(), "fixture") {
		t.Fatalf("unsafe URL error: %v", err)
	}
}

func sampleReport() *diff.Report {
	return &diff.Report{
		DriftedEndpoints: 3,
		BreakingCount:    1,
		WarningCount:     1,
		ZombieCount:      1,
		Endpoints: []diff.EndpointDrift{
			{
				Method: "POST", Path: "/api/items", Severity: diff.SeverityBreaking,
				Items: []diff.DriftItem{{ChangeType: diff.ChangeTypeTypeChanged, Path: "requestBody.price", Message: "price type changed"}},
			},
			{
				Method: "GET", Path: "/api/metrics", Severity: diff.SeverityWarning,
				Items: []diff.DriftItem{{ChangeType: diff.ChangeTypeMissingInDoc, Path: "endpoint", Message: "new endpoint"}},
			},
			{
				Method: "DELETE", Path: "/api/legacy", Severity: diff.SeverityZombie,
				Items: []diff.DriftItem{{ChangeType: diff.ChangeTypeMissingInCode, Path: "endpoint", Message: "removed from code"}},
			},
		},
	}
}

func TestGenerateMarkdownZH(t *testing.T) {
	b, err := Generate(sampleReport(), Options{Format: "markdown", UILang: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"破坏性变更", "新增接口", "已下线接口", "POST /api/items"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in:\n%s", want, s)
		}
	}
}

func TestGenerateJSON(t *testing.T) {
	b, err := Generate(sampleReport(), Options{Format: "json"})
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["breaking"] == nil || doc["added"] == nil {
		t.Fatalf("%v", doc)
	}
}

func TestWebhookPayloads(t *testing.T) {
	md := "# test"
	cases := []struct {
		name string
		typ  WebhookType
		want string
	}{
		{"generic", WebhookGeneric, `"markdown"`},
		{"feishu", WebhookFeishu, `"msg_type":"post"`},
		{"dingtalk", WebhookDingtalk, `"msgtype":"markdown"`},
		{"wecom", WebhookWecom, `"msgtype":"markdown"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				got = string(b)
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()
			if err := PostWebhook(srv.URL, tc.typ, md, srv.Client()); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("body=%s want contains %s", got, tc.want)
			}
		})
	}
}
