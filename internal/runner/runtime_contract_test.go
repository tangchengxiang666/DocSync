package runner_test

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/parser"
	"github.com/tangchengxiang666/DocSync/internal/patch"
)

// Expected operations come from framework routing, request probes and API
// descriptions. Compare the exported contract, including unexpected routes
// and response codes that comparing only the preferred 2xx would miss.
func TestRuntimeContracts(t *testing.T) {
	for _, tc := range []struct {
		lang, file string
		operations []string // method, path, status, then parameter keys
	}{
		{"fastapi", "fastapi/app.py", []string{
			"GET /old/{id} 200 path.id query.q", "GET /new/{id} 200 path.id query.q",
			"POST /events 202 query.tag", "PUT /events 202 query.tag", "GET /ping 200",
			"HEAD /meta 200", "OPTIONS /meta 200", "TRACE /trace 200", "GET /items 200",
		}},
		{"django", "django/urls.py", []string{
			"POST /create 201", "HEAD /info 200", "OPTIONS /info 200",
			"GET /list 200", "POST /list 201", "GET /api/books 200", "POST /api/books 201",
			"GET /api/books/{pk} 200 path.pk", "PUT /api/books/{pk} 200 path.pk",
			"PATCH /api/books/{pk} 200 path.pk", "DELETE /api/books/{pk} 204 path.pk",
			"GET /api/books/recent 200", "POST /api/books/{pk}/archive 200 path.pk",
		}},
		{"flask", "flask/app.py", []string{"POST /json 201", "PATCH /edit 202", "HEAD /ping 204", "OPTIONS /ping 204"}},
		{"express", "express/app.js", []string{"POST /create 201", "DELETE /empty 204", "PUT /events 202", "GET /ok 200"}},
		{"gin", "gin/server.go", []string{
			"POST /accepted 202", "DELETE /empty 204", "POST /literal 201", "GET /items/{id} 200 path.id query.q",
			"GET /found 302", "GET /temp 307", "GET /permanent 308",
		}},
		{"nestjs", "nest/api.controller.ts", []string{"HEAD /audit/info 200", "OPTIONS /audit/info 200", "POST /audit/accepted 202", "GET /audit/end 200"}},
		{"aspnet", "asp/ItemsController.cs", []string{
			"GET /api/Items/detail/{id} 200 path.id", "POST /api/Items/change 202", "GET /api/Items/other 200",
			"HEAD /api/Items/info 204", "OPTIONS /api/Items/info 204",
		}},
		{"spring-boot", "spring/Audit.java", []string{
			"HEAD /audit/info 204", "OPTIONS /audit/info 204", "POST /audit/run 202", "GET /audit/search 200 query.filter.name",
		}},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			src := filepath.Join("testdata", "runtime", filepath.Dir(tc.file))
			p, _, err := parser.Resolve(tc.lang, src)
			if err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{"full", "relative", "absolute"} {
				t.Run(mode, func(t *testing.T) {
					var c *ir.Contract
					var err error
					if mode == "full" {
						c, err = p.Parse(src)
					} else {
						changed := filepath.Base(tc.file)
						if mode == "absolute" {
							changed, err = filepath.Abs(filepath.Join(src, changed))
							if err != nil {
								t.Fatal(err)
							}
						}
						c, err = p.(parser.IncrementalParser).ParseChanged(src, []string{changed})
					}
					if err != nil {
						t.Fatal(err)
					}
					data, _, err := patch.Export(c, patch.Options{})
					if err != nil {
						t.Fatal(err)
					}
					doc, err := openapi.LoadBytes(data, true)
					if err != nil {
						t.Fatal(err)
					}
					if len(doc.Endpoints) != len(tc.operations) {
						t.Errorf("exported %d operations, want %d", len(doc.Endpoints), len(tc.operations))
					}
					for _, expected := range tc.operations {
						parts := strings.Fields(expected)
						op := operation(t, doc, parts[0], parts[1])
						assertStatus(t, op, parts[2])
						assertParams(t, op, parts[3:]...)
						if (parts[2] == "204" || strings.HasPrefix(parts[2], "3")) && op.Responses[parts[2]] != nil {
							t.Errorf("%s has an unexpected schema for %s", op.Path, parts[2])
						}
					}
					checkRuntimeFields(t, tc.lang, doc)
				})
			}
		})
	}
}

func checkRuntimeFields(t *testing.T, lang string, doc *ir.Contract) {
	t.Helper()
	fields := func(s *ir.Schema, want ...string) {
		t.Helper()
		if s == nil || !slices.Equal(slices.Sorted(maps.Keys(s.Properties)), want) {
			t.Fatalf("want fields %v, got %+v", want, s)
		}
	}
	switch lang {
	case "fastapi":
		for _, method := range []string{"POST", "PUT"} {
			s := operation(t, doc, method, "/events").Responses["202"]
			if s == nil || s.Type != "string" {
				t.Errorf("expected a string response, got %+v", s)
			}
		}
	case "django":
		for _, path := range []string{"/list", "/api/books"} {
			list := operation(t, doc, "GET", path).Responses["200"]
			if list == nil || list.Type != "array" {
				t.Fatalf("%s: expected an array, got %+v", path, list)
			}
			fields(list.Items, "name", "qty")
			create := operation(t, doc, "POST", path)
			fields(create.RequestBody, "name", "qty")
			fields(create.Responses["201"], "name", "qty")
		}
		for _, method := range []string{"GET", "PUT", "PATCH"} {
			detail := operation(t, doc, method, "/api/books/{pk}")
			fields(detail.Responses["200"], "name", "qty")
			if method != "GET" {
				fields(detail.RequestBody, "name", "qty")
				if detail.RequestBody.Properties["qty"].Required != (method == "PUT") {
					t.Errorf("%s: wrong qty requiredness", method)
				}
			}
		}
		if recent := operation(t, doc, "GET", "/api/books/recent").Responses["200"]; recent == nil || recent.Type != "array" || recent.Items == nil || len(recent.Items.Properties) != 0 {
			t.Errorf("custom list unexpectedly used the book serializer: %+v", recent)
		}
		archive := operation(t, doc, "POST", "/api/books/{pk}/archive")
		if archive.RequestBody != nil || archive.Responses["200"] == nil || archive.Responses["200"].Type != "object" || len(archive.Responses["200"].Properties) != 0 {
			t.Errorf("custom action inherited CRUD defaults: %+v", archive)
		}
		ep := operation(t, doc, "POST", "/create")
		fields(ep.RequestBody, "count", "secret", "title")
		fields(ep.Responses["201"], "count", "label", "slug", "title")
		for name, field := range ep.RequestBody.Properties {
			if field.Required != (name != "count") {
				t.Errorf("unexpected requiredness for %s", name)
			}
		}
	case "flask":
		create := operation(t, doc, "POST", "/json")
		if create.Summary != "Create a resource." {
			t.Errorf("lost view docstring: %q", create.Summary)
		}
		fields(create.RequestBody, "name")
		fields(operation(t, doc, "PATCH", "/edit").RequestBody, "name")
	case "express":
		fields(operation(t, doc, "POST", "/create").RequestBody, "title")
	case "gin":
		fields(operation(t, doc, "POST", "/accepted").Responses["202"], "id")
		fields(operation(t, doc, "POST", "/literal").Responses["201"], "ok")
		item := operation(t, doc, "GET", "/items/{id}").Responses["200"]
		fields(item, "again", "id", "item", "name")
		for name, field := range item.Properties {
			if field.Type != "string" {
				t.Errorf("Gin response %s: got %s, want string", name, field.Type)
			}
		}
	}
}

func TestDRFPartialUpdateKeepsSeparateNestedSchemas(t *testing.T) {
	c := scanFixture(t, "django", map[string]string{"urls.py": `
class ChildSerializer(serializers.Serializer):
    qty = serializers.IntegerField(allow_null=True)
    optional = serializers.CharField(default="n/a")
class ParentSerializer(serializers.Serializer):
    child = ChildSerializer()
    kids = ChildSerializer(many=True)
class Edit(generics.UpdateAPIView):
    serializer_class = ParentSerializer
urlpatterns = [path("edit/", Edit.as_view())]
`})
	data, _, err := patch.Export(c, patch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi.LoadBytes(data, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"PATCH", "PUT"} {
		body := operation(t, doc, method, "/edit").RequestBody
		if body == nil || body.Properties["kids"] == nil {
			t.Fatalf("%s: missing request schema", method)
		}
		for _, obj := range []*ir.Schema{body.Properties["child"], body.Properties["kids"].Items} {
			if obj == nil || obj.Properties["qty"] == nil || obj.Properties["optional"] == nil ||
				obj.Properties["qty"].Required != (method == "PUT") || obj.Properties["optional"].Required {
				t.Errorf("%s: incorrect nested requirements: %+v", method, obj)
			}
		}
	}
}
