package yapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter"
)

func TestYApiLoadAndImport(t *testing.T) {
	token := "secret-yapi-token"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/project/get":
			_, _ = w.Write([]byte(`{"errcode":0,"data":{"_id":99,"basepath":"/v1"}}`))
		case "/api/interface/list":
			_, _ = w.Write([]byte(`{"errcode":0,"data":[{"_id":1}]}`))
		case "/api/interface/get":
			_, _ = w.Write([]byte(`{"errcode":0,"data":{"method":"GET","path":"/ping","title":"Ping","req_query":[],"req_params":[],"req_headers":[],"req_body_type":"json","req_body_other":"{}","res_body":"{\"ok\":true}"}}`))
		case "/api/open/import_data":
			_ = r.ParseForm()
			if r.Form.Get("merge") != "good" {
				http.Error(w, "bad merge", 400)
				return
			}
			_, _ = w.Write([]byte(`{"errcode":0,"data":{}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, Token: token, ProjectID: 99}
	contract, err := c.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(contract.Endpoints) != 1 || contract.Endpoints[0].Path != "/v1/ping" {
		t.Fatalf("endpoints %+v", contract.Endpoints)
	}
	_, err = c.Sync(t.Context(), []byte(`{"openapi":"3.0.3","paths":{"/v1/ping":{"get":{"responses":{"200":{"description":"ok"}}}}}}`), adapter.SyncOptions{YApiMerge: "good", YApiCat: "Order"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestYApiErrcodeAndRedaction(t *testing.T) {
	token := "leak-me-not"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":40011,"errmsg":"bad token"}`))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Token: token}
	_, err := c.Load()
	if err == nil {
		t.Fatal("expected errcode error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("token leaked: %v", err)
	}
}

func TestParseIDListPagedAndArray(t *testing.T) {
	paged := json.RawMessage(`{"count":2,"total":2,"list":[{"_id":10},{"_id":20}]}`)
	ids, err := parseIDList(paged)
	if err != nil || len(ids) != 2 || ids[0] != 10 || ids[1] != 20 {
		t.Fatalf("paged: %v %v", ids, err)
	}
	arr := json.RawMessage(`[{"_id":3}]`)
	ids2, err := parseIDList(arr)
	if err != nil || len(ids2) != 1 || ids2[0] != 3 {
		t.Fatalf("array: %v %v", ids2, err)
	}
}