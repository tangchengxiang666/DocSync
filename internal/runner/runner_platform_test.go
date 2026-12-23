package runner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDocPostmanLocal(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "c.postman_collection.json")
	_ = os.WriteFile(p, []byte(`{"info":{"schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[{"name":"Ping","request":{"method":"GET","url":"/ping"}}]}`), 0644)
	c, err := LoadDoc(DocSource{PostmanCollection: p})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("got %d endpoints", len(c.Endpoints))
	}
}

func TestLoadDocConflict(t *testing.T) {
	_, err := LoadDoc(DocSource{SpecFile: "a.yaml", PostmanCollection: "b.json"})
	if err == nil {
		t.Fatal("expected conflict error")
	}
}