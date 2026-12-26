package postman

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tangchengxiang666/DocSync/internal/adapter"
	"github.com/tangchengxiang666/DocSync/internal/adapter/cache"
)

func TestLocalCollectionParseAndSyncPreservesAuth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.postman_collection.json")
	coll := `{
  "info": {"name": "Demo", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "auth": {"type": "bearer"},
  "variable": [{"key": "baseUrl", "value": "http://localhost"}],
  "event": [{"listen": "test", "script": {"exec": ["pm.test('ok', function(){});"]}}],
  "item": [{
    "name": "Get",
    "request": {
      "method": "GET",
      "url": "{{baseUrl}}/api/:id",
      "header": [{"key": "X-Trace", "value": "1", "disabled": true}]
    },
    "response": [{"name": "200", "body": "{\"id\":1}"}]
  }]
}`
	if err := os.WriteFile(path, []byte(coll), 0644); err != nil {
		t.Fatal(err)
	}
	c := &Client{Collection: path}
	contract, err := c.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(contract.Endpoints) != 1 || contract.Endpoints[0].Path != "/api/{id}" {
		t.Fatalf("path=%q endpoints=%+v", contract.Endpoints[0].Path, contract.Endpoints)
	}
	patch := []byte(`{"openapi":"3.0.3","paths":{"/api/{id}":{"get":{"summary":"Updated","responses":{"200":{"description":"ok"}}}}}}`)
	_, err = c.Sync(t.Context(), patch, adapter.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"auth"`) || !strings.Contains(string(raw), `"event"`) {
		t.Fatalf("auth/event stripped: %s", raw)
	}
}

func TestRemoteCollectionCacheAndAPIKey(t *testing.T) {
	key := "postman-key-secret"
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Api-Key") != key {
			http.Error(w, "no key", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"collection":{"info":{"name":"c"},"item":[]}}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	cacheKey := srv.URL + "|uid-1"
	defer cache.Invalidate("postman", cacheKey)

	c := &Client{Collection: "uid-1", APIKey: key, BaseURL: srv.URL, CacheTTL: 30 * time.Second}
	if _, err := c.Load(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Load(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("expected cache hit, calls=%d", calls)
	}
	_, err := c.Sync(t.Context(), []byte(`{"openapi":"3.0.3","paths":{"/x":{"get":{"responses":{"200":{"description":"ok"}}}}}}`), adapter.SyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Load()
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("expected GET+GET+PUT reload, calls=%d", calls)
	}
}

func TestIsLocalCollectionPath(t *testing.T) {
	if !IsLocalCollectionPath("foo.postman_collection.json", "") {
		t.Fatal("json suffix")
	}
	var tmp map[string]any
	_ = json.Unmarshal([]byte(`{}`), &tmp)
}

func TestNormalizePostmanPathSegments(t *testing.T) {
	got := normalizePostmanPath("{{HOST}}:8080/api/users/:userId/items?x=1#frag")
	if got != "/api/users/{userId}/items" {
		t.Fatalf("got %q", got)
	}
}

func TestSyncNewEndpointIntoNestedFolder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.postman_collection.json")
	coll := `{
  "info": {"name": "Empty", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
  "item": []
}`
	if err := os.WriteFile(path, []byte(coll), 0644); err != nil {
		t.Fatal(err)
	}
	patch := []byte(`{"openapi":"3.0.3","paths":{"/orders/v2/list":{"get":{"summary":"List","responses":{"200":{"description":"ok"}}}}}}`)
	c := &Client{Collection: path}
	_, err := c.Sync(t.Context(), patch, adapter.SyncOptions{TargetFolderPath: "Order/V2"})
	if err != nil {
		t.Fatal(err)
	}
	contract, err := c.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(contract.Endpoints) != 1 || contract.Endpoints[0].Path != "/orders/v2/list" {
		t.Fatalf("after sync load: %+v", contract.Endpoints)
	}
}

func TestMergeURLPreservingHostStringPrefix(t *testing.T) {
	req := map[string]any{"url": "{{baseUrl}}/legacy/path"}
	mergeURLPreservingHost(req, "/api/ping", nil)
	if s, ok := req["url"].(string); !ok || s != "{{baseUrl}}/api/ping" {
		t.Fatalf("url=%v", req["url"])
	}
	req2 := map[string]any{"url": "{{baseUrl}}/x"}
	mergeURLPreservingHost(req2, "/", nil)
	if s, ok := req2["url"].(string); !ok || s != "{{baseUrl}}" {
		t.Fatalf("root path url=%v", req2["url"])
	}
}