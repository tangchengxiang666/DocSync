package diff

import (
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestSourceToSourceRemovedEndpointBreaking(t *testing.T) {
	base := &ir.Contract{Endpoints: []ir.Endpoint{
		{Method: "GET", Path: "/api/foo"},
	}}
	head := &ir.Contract{Endpoints: []ir.Endpoint{}}
	rep := CompareWithOptions(head, base, CompareOptions{SourceToSource: true})
	if rep.BreakingCount != 1 {
		t.Fatalf("breaking=%d want 1", rep.BreakingCount)
	}
	if rep.ZombieCount != 0 {
		t.Fatalf("zombie=%d want 0", rep.ZombieCount)
	}
	if rep.Endpoints[0].Items[0].ChangeType != ChangeTypeRemoved {
		t.Fatalf("change=%s", rep.Endpoints[0].Items[0].ChangeType)
	}
}

func TestSourceToSourceAddedEndpointWarning(t *testing.T) {
	base := &ir.Contract{}
	head := &ir.Contract{Endpoints: []ir.Endpoint{
		{Method: "POST", Path: "/api/bar"},
	}}
	rep := CompareWithOptions(head, base, CompareOptions{SourceToSource: true})
	if rep.WarningCount != 1 || rep.BreakingCount != 0 {
		t.Fatalf("breaking=%d warning=%d", rep.BreakingCount, rep.WarningCount)
	}
	if rep.Endpoints[0].Items[0].ChangeType != ChangeTypeAdded {
		t.Fatalf("change=%s", rep.Endpoints[0].Items[0].ChangeType)
	}
}

func TestSourceToSourceRemovedHeader(t *testing.T) {
	base := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "GET", Path: "/h",
		Parameters: []ir.Parameter{{Name: "X-Auth", In: "header", Required: true}},
	}}}
	head := &ir.Contract{Endpoints: []ir.Endpoint{{Method: "GET", Path: "/h"}}}
	repDoc := CompareWithOptions(head, base, CompareOptions{})
	repSrc := CompareWithOptions(head, base, CompareOptions{SourceToSource: true})
	if countRemoved(repDoc) != 0 {
		t.Fatal("doc mode should ignore removed gateway headers")
	}
	if countRemoved(repSrc) != 1 {
		t.Fatal("source mode should report removed header")
	}
}

func TestSourceToSourceAddedFieldChangeType(t *testing.T) {
	base := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "GET", Path: "/x",
		RequestBody: &ir.Schema{
			Type: "object", Properties: map[string]*ir.Schema{"a": {Type: "string"}},
		},
	}}}
	head := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "GET", Path: "/x",
		RequestBody: &ir.Schema{
			Type: "object", Properties: map[string]*ir.Schema{
				"a": {Type: "string"},
				"b": {Type: "string", Required: true},
			},
		},
	}}}
	rep := CompareWithOptions(head, base, CompareOptions{SourceToSource: true})
	var found bool
	for _, ep := range rep.Endpoints {
		for _, it := range ep.Items {
			if it.Path == "requestBody.b" && it.ChangeType == ChangeTypeAdded && strings.Contains(it.Message, "added in head") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("items=%+v", rep.Endpoints)
	}
}

func TestSourceToSourceDescriptionRemoved(t *testing.T) {
	base := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "GET", Path: "/d",
		Summary: "old summary",
	}}}
	head := &ir.Contract{Endpoints: []ir.Endpoint{{
		Method: "GET", Path: "/d",
		Summary: "",
	}}}
	rep := CompareWithOptions(head, base, CompareOptions{SourceToSource: true, CheckDescriptions: true})
	var found bool
	for _, ep := range rep.Endpoints {
		for _, it := range ep.Items {
			if it.ChangeType == ChangeTypeDescriptionChanged && strings.Contains(it.Message, "removed in head") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("endpoints=%+v", rep.Endpoints)
	}
}

func countRemoved(rep *Report) int {
	n := 0
	for _, ep := range rep.Endpoints {
		for _, it := range ep.Items {
			if it.ChangeType == ChangeTypeRemoved && it.Path == "header.X-Auth" {
				n++
			}
		}
	}
	return n
}