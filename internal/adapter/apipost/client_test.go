package apipost

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter"
)

func TestApiPostExportImport(t *testing.T) {
	token := "apipost-secret"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "auth", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/open/apis/project/export_openapi":
			_, _ = w.Write([]byte(`{"openapi":"3.0.3","info":{"title":"t","version":"1"},"paths":{"/ping":{"get":{"responses":{"200":{"description":"ok"}}}}}}`))
		case "/open/apis/project/import_openapi":
			_, _ = w.Write([]byte(`{"code":0}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{ProjectID: "p1", Token: token, BaseURL: srv.URL}
	contract, err := c.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(contract.Endpoints) != 1 {
		t.Fatalf("got %d endpoints", len(contract.Endpoints))
	}
	_, err = c.Sync(t.Context(), []byte(`{"openapi":"3.0.3","paths":{"/ping":{"get":{"responses":{"200":{"description":"ok"}}}}}}`), adapter.SyncOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
}

func TestApiPostRedaction(t *testing.T) {
	token := "hide-token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "fail", 500)
	}))
	defer srv.Close()
	c := &Client{ProjectID: "p1", Token: token, BaseURL: srv.URL}
	_, err := c.Load()
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("token leaked: %v", err)
	}
}

func TestApiPostHTTP200BusinessError(t *testing.T) {
	token := "tok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":401,"message":"unauthorized project"}`))
	}))
	defer srv.Close()
	c := &Client{ProjectID: "p1", Token: token, BaseURL: srv.URL}
	_, err := c.Load()
	if err == nil {
		t.Fatal("expected business error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("token leaked: %v", err)
	}
	if !strings.Contains(err.Error(), "unauthorized project") {
		t.Fatalf("unexpected: %v", err)
	}
}