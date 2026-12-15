package springboot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPageVOFieldGenerics(t *testing.T) {
	p := filepath.Join("..", "..", "..", "examples", "spring-boot-demo", "src", "main", "java", "com", "demo", "social", "PageVO.java")
	data, _ := os.ReadFile(p)
	main, _, err := ParseFile(string(data), "")
	if err != nil || main == nil {
		t.Fatal(err)
	}
	var list FieldDecl
	for _, f := range main.Fields {
		if f.Name == "list" {
			list = f
		}
	}
	if list.Name == "" {
		t.Fatal("no list field")
	}
	if list.Type.Name != "List" || len(list.Type.Args) != 1 || list.Type.Args[0].Name != "T" {
		t.Fatalf("list type %+v", list.Type)
	}
}