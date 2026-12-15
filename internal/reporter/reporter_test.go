package reporter

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/diff"
)

func TestTextRequiredChangedAndFormat(t *testing.T) {
	var buf bytes.Buffer
	report := &diff.Report{
		CheckedEndpoints: 1,
		DriftedEndpoints: 1,
		BreakingCount:    1,
		Endpoints: []diff.EndpointDrift{{
			Method: "GET", Path: "/x", Severity: diff.SeverityBreaking,
			Items: []diff.DriftItem{{
				ChangeType: diff.ChangeTypeRequiredChanged,
				Path:       "requestBody.id",
				Message:    "field became required",
			}, {
				ChangeType: diff.ChangeTypeTypeChanged,
				Path:       "requestBody.t",
				OldType:    "string(date-time)",
				NewType:    "string(uuid)",
			}},
		}},
	}
	WriteText(&buf, report, true)
	out := buf.String()
	if !strings.Contains(out, "~ requestBody.id: field became required") {
		t.Fatal(out)
	}
	if !strings.Contains(out, "string(date-time) -> string(uuid)") {
		t.Fatal(out)
	}
}

func TestMarkdownNilReport(t *testing.T) {
	var buf bytes.Buffer
	WriteMarkdown(&buf, nil)
	if !strings.Contains(buf.String(), "Checked **0**") {
		t.Fatal(buf.String())
	}
}

func TestJSONRoundTrip(t *testing.T) {
	report := &diff.Report{CheckedEndpoints: 2}
	var buf bytes.Buffer
	if err := WriteJSON(&buf, report); err != nil {
		t.Fatal(err)
	}
	var decoded diff.Report
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.CheckedEndpoints != 2 {
		t.Fatal(decoded)
	}
}