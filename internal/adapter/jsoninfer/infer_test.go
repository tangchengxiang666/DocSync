package jsoninfer

import (
	"testing"
)

func TestPreprocessAndInfer(t *testing.T) {
	raw := []byte(`{"userId": {{uid}}, "name": "{{userName}}"}`)
	sch, err := FromJSONExample(raw)
	if err != nil {
		t.Fatal(err)
	}
	if sch == nil || sch.Properties["userId"] == nil || sch.Properties["name"] == nil {
		t.Fatalf("schema %+v", sch)
	}
}

func TestMergeSchemas(t *testing.T) {
	a, _ := FromJSONExample([]byte(`{"a":1}`))
	b, _ := FromJSONExample([]byte(`{"b":2}`))
	m := MergeSchemas(a, b)
	if m.Properties["a"] == nil || m.Properties["b"] == nil {
		t.Fatalf("merge failed %+v", m.Properties)
	}
}

func TestToJSONExample(t *testing.T) {
	s, _ := FromJSONExample([]byte(`{"id":1,"tags":["x"]}`))
	b, err := ToJSONExample(s)
	if err != nil || len(b) == 0 {
		t.Fatalf("example: %v %s", err, b)
	}
}

func TestTryInferBusinessJSONWithTypeField(t *testing.T) {
	raw := []byte(`{"type":"product","name":"widget","price":9.99}`)
	sch, err := TryInfer(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if sch == nil || sch.Properties["name"] == nil || sch.Properties["type"] == nil {
		t.Fatalf("expected example inference, got %+v", sch)
	}
	if sch.Properties["name"].Type != "string" {
		t.Fatalf("name type=%q", sch.Properties["name"].Type)
	}
}