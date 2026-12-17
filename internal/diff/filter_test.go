package diff

import (
	"testing"
)

func TestMatchSegmentGlob(t *testing.T) {
	if !matchSegmentGlob("user*", "user") {
		t.Fatal("user*")
	}
	if !matchSegmentGlob("a*b*", "ab") {
		t.Fatal("a*b*")
	}
	if !matchSegmentGlob("a**", "ab") {
		t.Fatal("a**")
	}
}

func TestMatchPathPattern(t *testing.T) {
	if MatchPathPattern("", "/x") {
		t.Fatal("empty pattern")
	}
	if !MatchPathPattern("/internal/**", "/internal/a/b") {
		t.Fatal("**")
	}
	if !MatchPathPattern("/api/*/x", "/api/v1/x") {
		t.Fatal("*")
	}
	if MatchPathPattern("/api/*/x", "/api/v1/y/x") {
		t.Fatal("should not match extra segment")
	}
}

func TestApplyRulesIgnoreEndpointAndFields(t *testing.T) {
	rep := &Report{
		CheckedEndpoints: 2,
		Endpoints: []EndpointDrift{
			{
				Method: "DELETE", Path: "/social/report/legacy", Severity: SeverityZombie,
				Items: []DriftItem{{Severity: SeverityZombie, ChangeType: ChangeTypeMissingInCode, Path: "endpoint"}},
			},
			{
				Method: "POST", Path: "/users", Severity: SeverityWarning,
				Items: []DriftItem{
					{Severity: SeverityWarning, ChangeType: ChangeTypeAdded, Path: "response.200.traceId"},
					{Severity: SeverityWarning, ChangeType: ChangeTypeAdded, Path: "response.200.name"},
				},
			},
		},
	}
	out := ApplyRules(rep, FilterRules{
		IgnoreEndpoints: []string{"DELETE /social/report/legacy"},
		IgnoreFields:    []string{"*.traceId"},
	})
	if len(out.Endpoints) != 1 {
		t.Fatalf("endpoints=%d", len(out.Endpoints))
	}
	if len(out.Endpoints[0].Items) != 1 || out.Endpoints[0].Items[0].Path != "response.200.name" {
		t.Fatalf("items=%+v", out.Endpoints[0].Items)
	}
}

func TestSeverityOverrides(t *testing.T) {
	rep := &Report{Endpoints: []EndpointDrift{{
		Method: "GET", Path: "/x", Severity: SeverityWarning,
		Items: []DriftItem{{Severity: SeverityWarning, ChangeType: ChangeTypeAdded, Path: "a"}},
	}}}
	out := ApplyRules(rep, FilterRules{SeverityOverrides: map[string]string{"added": "breaking"}})
	if out.BreakingCount != 1 || out.Endpoints[0].Severity != SeverityBreaking {
		t.Fatalf("%+v", out)
	}
	out2 := ApplyRules(rep, FilterRules{SeverityOverrides: map[string]string{"added": "ignore"}})
	if len(out2.Endpoints) != 0 {
		t.Fatalf("expected ignore")
	}
}

func TestApplyRulesEndpointSortAfterSeverityOverride(t *testing.T) {
	rep := &Report{
		CheckedEndpoints: 3,
		Endpoints: []EndpointDrift{
			{Method: "GET", Path: "/z", Severity: SeverityWarning, Items: []DriftItem{
				{Severity: SeverityWarning, ChangeType: ChangeTypeAdded, Path: "a"},
			}},
			{Method: "GET", Path: "/a", Severity: SeverityWarning, Items: []DriftItem{
				{Severity: SeverityWarning, ChangeType: ChangeTypeAdded, Path: "b"},
			}},
			{Method: "DELETE", Path: "/x", Severity: SeverityZombie, Items: []DriftItem{
				{Severity: SeverityZombie, ChangeType: ChangeTypeMissingInCode, Path: "endpoint"},
			}},
		},
	}
	out := ApplyRules(rep, FilterRules{SeverityOverrides: map[string]string{"missing_in_code": "breaking"}})
	if len(out.Endpoints) < 2 {
		t.Fatalf("endpoints=%d", len(out.Endpoints))
	}
	if out.Endpoints[0].Severity != SeverityBreaking {
		t.Fatalf("first severity=%v", out.Endpoints[0].Severity)
	}
	for i := 1; i < len(out.Endpoints); i++ {
		rank := map[Severity]int{SeverityBreaking: 0, SeverityWarning: 1, SeverityZombie: 2}
		if rank[out.Endpoints[i-1].Severity] > rank[out.Endpoints[i].Severity] {
			t.Fatalf("order broken at %d: %v then %v", i, out.Endpoints[i-1].Severity, out.Endpoints[i].Severity)
		}
	}
}

func TestApplyRulesPreservesSourceMeta(t *testing.T) {
	rep := &Report{
		Mode: "source", BaseRef: "main", HeadRef: "WORKTREE",
		Endpoints: []EndpointDrift{{
			Method: "GET", Path: "/x", Severity: SeverityWarning,
			Items: []DriftItem{{Severity: SeverityWarning, ChangeType: ChangeTypeAdded, Path: "endpoint"}},
		}},
	}
	out := ApplyRules(rep, FilterRules{})
	if out.Mode != "source" || out.BaseRef != "main" || out.HeadRef != "WORKTREE" {
		t.Fatalf("%+v", out)
	}
}