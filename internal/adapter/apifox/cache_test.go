package apifox

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestApifoxCacheHitAndInvalidateOnImport(t *testing.T) {
	t.Setenv("DOCSYNC_NO_CACHE", "")
	var exportCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/projects/proj-cache/export-openapi":
			atomic.AddInt32(&exportCalls, 1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"openapi":"3.0.3","info":{"title":"t","version":"1.0"},"paths":{"/ping":{"get":{"responses":{"200":{"description":"ok"}}}}}}`))
		case r.URL.Path == "/v1/projects/proj-cache/import-openapi":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"counters":{"endpointCreated":1}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	defer InvalidateCache(srv.URL, "proj-cache", 0)

	c := &Client{
		ProjectID: "proj-cache",
		Token:     "tok",
		BaseURL:   srv.URL,
		CacheTTL:  30 * time.Second,
	}

	if _, err := c.Load(); err != nil {
		t.Fatalf("first load: %v", err)
	}
	if _, err := c.Load(); err != nil {
		t.Fatalf("second load (cache hit): %v", err)
	}
	if got := atomic.LoadInt32(&exportCalls); got != 1 {
		t.Fatalf("expected 1 export HTTP call due to cache hit, got %d", got)
	}

	if _, err := c.ImportOpenAPI(context.Background(), []byte(`{"openapi":"3.0.3","paths":{}}`), ImportOptions{}); err != nil {
		t.Fatalf("import: %v", err)
	}
	if _, err := c.Load(); err != nil {
		t.Fatalf("third load (after invalidation): %v", err)
	}
	if got := atomic.LoadInt32(&exportCalls); got != 2 {
		t.Fatalf("expected 2 export HTTP calls after import invalidation, got %d", got)
	}
}
