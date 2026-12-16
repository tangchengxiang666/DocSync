package springboot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseControllerMappings(t *testing.T) {
	root := filepath.Join("..", "..", "..", "examples", "spring-boot-demo", "src", "main", "java", "com", "demo", "social", "ReportController.java")
	data, err := os.ReadFile(root)
	if err != nil {
		t.Skip(err)
	}
	main, _, err := ParseFile(string(data), "")
	if err != nil || main == nil {
		t.Fatalf("parse: %v", err)
	}
	if _, ok := detectControllerMode(main, nil); !ok {
		t.Fatalf("expected rest controller, anns=%v", main.Anns)
	}
	paths := mappingPaths(classMappings(main, nil))
	if len(paths) != 1 || paths[0] != "/social/report" {
		t.Fatalf("class paths %v anns=%+v", paths, main.Anns)
	}
}