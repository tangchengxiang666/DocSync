package url

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSpecErrorOmitsURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	for _, raw := range []string{srv.URL + "/fixture?custom=fixture", "https://example.invalid/%zz?key=fixture"} {
		_, err := (&URLAdapter{URL: raw}).Load()
		if err == nil || strings.Contains(err.Error(), "fixture") {
			t.Fatalf("unexpected diagnostic: %v", err)
		}
	}
}

func TestURLAdapterJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"openapi":"3.0.0","paths":{"/a":{"get":{"responses":{"200":{"description":"ok"}}}}}}`))
	}))
	defer srv.Close()

	c, err := (&URLAdapter{URL: srv.URL}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].Method != "GET" {
		t.Fatalf("%+v", c.Endpoints)
	}
}

func TestURLAdapterYAML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/yaml")
		_, _ = w.Write([]byte("openapi: 3.0.0\npaths:\n  /b:\n    post:\n      responses:\n        '200':\n          description: ok\n"))
	}))
	defer srv.Close()

	c, err := (&URLAdapter{URL: srv.URL}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].Method != "POST" {
		t.Fatalf("%+v", c.Endpoints)
	}
}

func TestURLAdapterCustomHeaders(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Custom")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"openapi":"3.0.0","paths":{}}`))
	}))
	defer srv.Close()

	_, err := (&URLAdapter{
		URL:     srv.URL,
		Headers: map[string]string{"X-Custom": "secret-value"},
	}).Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != "secret-value" {
		t.Fatalf("header=%q", got)
	}
}

func TestURLAdapterNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()

	_, err := (&URLAdapter{URL: srv.URL}).Load()
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestURLAdapterMissingHost(t *testing.T) {
	_, err := (&URLAdapter{URL: "http:///spec.json"}).Load()
	if err == nil {
		t.Fatal("expected missing host error")
	}
}

func TestURLAdapterIllegalScheme(t *testing.T) {
	_, err := (&URLAdapter{URL: "file:///tmp/spec.json"}).Load()
	if err == nil {
		t.Fatal("expected scheme error")
	}
}

func TestURLAdapterTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	_, err := (&URLAdapter{
		URL:     srv.URL,
		Timeout: 50 * time.Millisecond,
	}).Load()
	if err == nil {
		t.Fatal("expected timeout error")
	}
}
