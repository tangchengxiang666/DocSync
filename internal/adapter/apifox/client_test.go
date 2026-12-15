package apifox

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientLoadExport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/projects/p1/export-openapi" {
			t.Fatalf("path=%s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Fatalf("auth")
		}
		_, _ = w.Write([]byte(`{"data":{"openapi":"3.0.0","paths":{"/x":{"get":{"responses":{"200":{"description":"ok"}}}}}}}`))
	}))
	defer srv.Close()

	c := &Client{ProjectID: "p1", Token: "tok", BaseURL: srv.URL}
	doc, err := c.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Endpoints) != 1 {
		t.Fatalf("%+v", doc.Endpoints)
	}
}

func TestClientMissingToken(t *testing.T) {
	t.Setenv("APIFOX_ACCESS_TOKEN", "")
	_, err := (&Client{ProjectID: "p1"}).Load()
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestClientNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "fail", http.StatusBadRequest)
	}))
	defer srv.Close()
	_, err := (&Client{ProjectID: "p1", Token: "tok", BaseURL: srv.URL}).Load()
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestImportDryRunNoRequest(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()
	c := &Client{ProjectID: "p1", Token: "tok", BaseURL: srv.URL}
	res, err := c.ImportOpenAPI(context.Background(), []byte(`{"openapi":"3.0.3"}`), ImportOptions{DryRun: true})
	if err != nil || res == nil || !res.Preview || called {
		t.Fatalf("err=%v res=%+v called=%v", err, res, called)
	}
}

func TestImportOpenAPIPayload(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/projects/p1/import-openapi" {
			t.Fatalf("path=%s", r.URL.Path)
		}
		if r.Header.Get("X-Apifox-Api-Version") != "2024-03-28" {
			t.Fatalf("version header")
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &body); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	c := &Client{ProjectID: "p1", Token: "tok", BaseURL: srv.URL}
	_, err := c.ImportOpenAPI(context.Background(), []byte(`{"openapi":"3.0.3","paths":{}}`), ImportOptions{TargetFolderID: 42})
	if err != nil {
		t.Fatal(err)
	}
	opts, _ := body["options"].(map[string]any)
	if opts["deleteUnmatchedResources"] != false {
		t.Fatalf("deleteUnmatchedResources=%v", opts["deleteUnmatchedResources"])
	}
	if opts["targetEndpointFolderId"] != float64(42) {
		t.Fatalf("folder=%v", opts["targetEndpointFolderId"])
	}
	if !strings.Contains(body["input"].(string), "3.0.3") {
		t.Fatalf("input")
	}
}