package springboot

import (
	"path/filepath"
	"testing"
)

func TestReportPageVOSchema(t *testing.T) {
	demo := filepath.Join("..", "..", "..", "examples", "spring-boot-demo", "src", "main", "java")
	r := NewResolver()
	if err := r.ScanDir(demo); err != nil {
		t.Fatal(err)
	}
	sch := r.JavaTypeToSchema(JavaType{Name: "ReportPageVO"}, "com.demo.social", nil, nil, nil, 0)
	if sch.Type != "object" {
		t.Fatalf("expected object got %+v", sch)
	}
}

func TestPageVOListItems(t *testing.T) {
	demo := filepath.Join("..", "..", "..", "examples", "spring-boot-demo", "src", "main", "java")
	r := NewResolver()
	_ = r.ScanDir(demo)
	jt := JavaType{Name: "PageVO", Args: []JavaType{{Name: "ReportPageVO"}}}
	sch := r.JavaTypeToSchema(jt, "com.demo.social", nil, nil, nil, 0)
	list := sch.Properties["list"]
	if list == nil || list.Items == nil || list.Items.Type != "object" {
		t.Fatalf("list %+v items %+v", list, list.Items)
	}
}

func TestPageResponseSchema(t *testing.T) {
	demo := filepath.Join("..", "..", "..", "examples", "spring-boot-demo", "src", "main", "java")
	p := New()
	c, err := p.Parse(demo)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range c.Endpoints {
		if ep.Method == "POST" && ep.Path == "/social/report/page" {
			data := ep.Responses["200"].Properties["data"]
			if data == nil {
				t.Fatal("no data")
			}
			list := data.Properties["list"]
			if list == nil || list.Type != "array" {
				t.Fatalf("list schema %+v", list)
			}
			if list.Items == nil || list.Items.Type != "object" {
				t.Fatalf("list items %+v", list.Items)
			}
			if _, ok := list.Items.Properties["auditorAvatarId"]; !ok {
				t.Fatal("missing auditorAvatarId on page item")
			}
			return
		}
	}
	t.Fatal("endpoint not found")
}