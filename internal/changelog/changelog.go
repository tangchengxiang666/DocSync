package changelog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter/httputil"
	"github.com/tangchengxiang666/DocSync/internal/diff"
)

// Options configures changelog generation.
type Options struct {
	Format string // markdown | json
	UILang string // zh | en
}

// Generate builds a frontend-facing changelog from a drift report.
func Generate(report *diff.Report, opts Options) ([]byte, error) {
	if report == nil {
		report = &diff.Report{}
	}
	format := strings.ToLower(strings.TrimSpace(opts.Format))
	if format == "" {
		format = "markdown"
	}
	if format != "markdown" && format != "json" {
		return nil, fmt.Errorf("unsupported format %q (use markdown or json)", opts.Format)
	}
	if format == "json" {
		return json.MarshalIndent(buildJSON(report), "", "  ")
	}
	lang := strings.ToLower(strings.TrimSpace(opts.UILang))
	if lang == "" {
		lang = "zh"
	}
	return []byte(buildMarkdown(report, lang)), nil
}

type doc struct {
	Breaking    []entry `json:"breaking"`
	Added       []entry `json:"added"`
	Updated     []entry `json:"updated"`
	Deprecated  []entry `json:"deprecated"`
	GeneratedAt string  `json:"generatedAt"`
}

type entry struct {
	Method  string   `json:"method"`
	Path    string   `json:"path"`
	Summary string   `json:"summary"`
	Details []string `json:"details,omitempty"`
}

func buildJSON(report *diff.Report) doc {
	out := doc{GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
	for _, ep := range report.Endpoints {
		e := entry{Method: ep.Method, Path: ep.Path}
		for _, it := range ep.Items {
			e.Details = append(e.Details, humanItem(it, "en"))
		}
		if len(ep.Items) == 0 && ep.Severity == diff.SeverityZombie {
			e.Summary = "Endpoint removed from code but still in API docs"
		}
		switch {
		case ep.Severity == diff.SeverityZombie:
			out.Deprecated = append(out.Deprecated, e)
		case ep.Severity == diff.SeverityBreaking:
			if len(ep.Items) == 1 && ep.Items[0].Path == "endpoint" && ep.Items[0].ChangeType == diff.ChangeTypeRemoved {
				e.Summary = "Endpoint removed"
			}
			out.Breaking = append(out.Breaking, e)
		case hasMissingInDoc(ep) && ep.Severity != diff.SeverityBreaking:
			e.Summary = "New endpoint in code"
			out.Added = append(out.Added, e)
		default:
			e.Summary = "Contract updated"
			out.Updated = append(out.Updated, e)
		}
	}
	return out
}

func hasMissingInDoc(ep diff.EndpointDrift) bool {
	for _, it := range ep.Items {
		if it.ChangeType == diff.ChangeTypeMissingInDoc || it.ChangeType == diff.ChangeTypeAdded {
			if it.Path == "endpoint" {
				return true
			}
		}
	}
	return false
}

func buildMarkdown(report *diff.Report, lang string) string {
	labels := map[string][4]string{
		"zh": {"破坏性变更", "新增接口", "字段与契约更新", "已下线接口"},
		"en": {"Breaking changes", "New endpoints", "Field & contract updates", "Removed / doc-only endpoints"},
	}
	sec := labels[lang]
	if sec[0] == "" {
		sec = labels["zh"]
	}
	var b strings.Builder
	if lang == "zh" {
		b.WriteString("# 联调变更通知\n\n")
		b.WriteString(fmt.Sprintf("> 生成时间：%s UTC\n\n", time.Now().UTC().Format("2006-01-02 15:04")))
	} else {
		b.WriteString("# API changelog for frontend\n\n")
		b.WriteString(fmt.Sprintf("> Generated at %s UTC\n\n", time.Now().UTC().Format("2006-01-02 15:04")))
	}
	writeSection(&b, sec[0], pick(report, 0))
	writeSection(&b, sec[1], pick(report, 1))
	writeSection(&b, sec[2], pick(report, 2))
	writeSection(&b, sec[3], pick(report, 3))
	if report.DriftedEndpoints == 0 {
		if lang == "zh" {
			b.WriteString("当前未发现需要前端关注的接口漂移。\n")
		} else {
			b.WriteString("No drift items require frontend action.\n")
		}
	}
	return b.String()
}

func pick(report *diff.Report, kind int) []diff.EndpointDrift {
	var out []diff.EndpointDrift
	for _, ep := range report.Endpoints {
		switch kind {
		case 0:
			if ep.Severity == diff.SeverityBreaking {
				out = append(out, ep)
			}
		case 1:
			if ep.Severity != diff.SeverityZombie && ep.Severity != diff.SeverityBreaking && hasMissingInDoc(ep) {
				out = append(out, ep)
			}
		case 2:
			if ep.Severity == diff.SeverityWarning && !hasMissingInDoc(ep) {
				out = append(out, ep)
			}
		case 3:
			if ep.Severity == diff.SeverityZombie {
				out = append(out, ep)
			}
		}
	}
	return out
}

func writeSection(b *strings.Builder, title string, eps []diff.EndpointDrift) {
	if len(eps) == 0 {
		return
	}
	b.WriteString("## ")
	b.WriteString(title)
	b.WriteByte('\n')
	b.WriteByte('\n')
	for _, ep := range eps {
		b.WriteString(fmt.Sprintf("- **%s %s**", strings.ToUpper(ep.Method), ep.Path))
		if len(ep.Items) == 0 {
			b.WriteByte('\n')
			continue
		}
		b.WriteByte('\n')
		for _, it := range ep.Items {
			b.WriteString("  - ")
			b.WriteString(it.Message)
			if it.Path != "" && it.Path != "endpoint" {
				b.WriteString(fmt.Sprintf(" (`%s`)", it.Path))
			}
			b.WriteByte('\n')
		}
	}
	b.WriteByte('\n')
}

func humanItem(it diff.DriftItem, lang string) string {
	if it.Message != "" {
		return it.Message
	}
	if lang == "zh" {
		return string(it.ChangeType) + " @ " + it.Path
	}
	return string(it.ChangeType) + " at " + it.Path
}

// WebhookType selects outbound notification payload shape.
type WebhookType string

const (
	WebhookGeneric  WebhookType = "generic"
	WebhookFeishu   WebhookType = "feishu"
	WebhookDingtalk WebhookType = "dingtalk"
	WebhookWecom    WebhookType = "wecom"
)

// PostWebhook sends markdown text to the given webhook URL.
func PostWebhook(url string, hookType WebhookType, markdown string, client *http.Client) error {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	body, contentType, err := webhookBody(hookType, markdown)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("invalid webhook URL")
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := client.Do(req)
	if err != nil {
		return httputil.RequestError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook HTTP %d", resp.StatusCode)
	}
	return nil
}

func webhookBody(hookType WebhookType, markdown string) ([]byte, string, error) {
	switch strings.ToLower(string(hookType)) {
	case "feishu":
		payload := map[string]any{
			"msg_type": "post",
			"content": map[string]any{
				"post": map[string]any{
					"zh_cn": map[string]any{
						"title":   "DocSync API 变更通知",
						"content": [][]map[string]string{{{"tag": "text", "text": markdown}}},
					},
				},
			},
		}
		b, err := json.Marshal(payload)
		return b, "application/json", err
	case "dingtalk":
		payload := map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]string{
				"title": "DocSync API 变更",
				"text":  markdown,
			},
		}
		b, err := json.Marshal(payload)
		return b, "application/json", err
	case "wecom":
		payload := map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]string{
				"content": markdown,
			},
		}
		b, err := json.Marshal(payload)
		return b, "application/json", err
	default:
		payload := map[string]string{"markdown": markdown}
		b, err := json.Marshal(payload)
		return b, "application/json", err
	}
}
