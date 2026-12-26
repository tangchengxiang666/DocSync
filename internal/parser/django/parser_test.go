package django

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestParseDRFRoutes(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `
from django.urls import path
from rest_framework.routers import DefaultRouter
from . import views

router = DefaultRouter()
router.register(r'drf/orders', views.OrderViewSet, basename='order')
urlpatterns = [
    path('drf/health/', views.health),
    path('drf/profile/', views.ProfileView.as_view()),
] + router.urls
`)
	write(t, dir, "views.py", `
from rest_framework.decorators import api_view
from rest_framework.views import APIView
from rest_framework.viewsets import ModelViewSet
from .serializers import OrderSerializer

@api_view(['GET'])
def health(request):
    pass

class ProfileView(APIView):
    def get(self, request):
        pass
    def put(self, request):
        pass

class OrderViewSet(ModelViewSet):
    serializer_class = OrderSerializer
`)
	write(t, dir, "serializers.py", `
from rest_framework import serializers
class OrderSerializer(serializers.Serializer):
    sku = serializers.CharField(required=True)
    qty = serializers.IntegerField(allow_null=True)
`)
	p := New()
	c, err := p.Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /drf/health",
		"GET /drf/profile",
		"PUT /drf/profile",
		"GET /drf/orders",
		"POST /drf/orders",
		"GET /drf/orders/{pk}",
	}
	got := map[string]bool{}
	for _, ep := range c.Endpoints {
		got[epKey(ep)] = true
	}
	for _, w := range want {
		if !got[w] {
			t.Fatalf("missing %s in %v", w, keys(c.Endpoints))
		}
	}
}

func TestParseChangedFiltersByDirtyFile(t *testing.T) {
	dir := t.TempDir()
	urls := filepath.Join(dir, "urls.py")
	write(t, dir, "urls.py", `
from django.urls import path
from . import views
urlpatterns = [path('drf/only/', views.only_here)]
`)
	write(t, dir, "views.py", `
from rest_framework.decorators import api_view
@api_view(['GET'])
def only_here(request):
    pass
@api_view(['GET'])
def elsewhere(request):
    pass
`)
	write(t, dir, "extra_urls.py", `
from django.urls import path
from . import views
urlpatterns = [path('drf/else/', views.elsewhere)]
`)
	c, err := New().ParseChanged(dir, []string{urls})
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range c.Endpoints {
		if strings.Contains(ep.Path, "else") {
			t.Fatalf("unexpected endpoint %+v", ep)
		}
	}
	if len(c.Endpoints) == 0 {
		t.Fatal("expected drf/only endpoint")
	}
}

func TestDjangoIncludePrefix(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "books"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "urls.py", `
from django.urls import path, include
urlpatterns = [
    path("api/", include("books.urls")),
]
`)
	write(t, filepath.Join(dir, "books"), "urls.py", `
from django.urls import path
from rest_framework.routers import DefaultRouter
from . import views
router = DefaultRouter()
router.register("books", views.BookViewSet)
urlpatterns = [
    path("summary/", views.book_summary),
]
`)
	write(t, filepath.Join(dir, "books"), "views.py", `
from rest_framework.decorators import api_view
from rest_framework.viewsets import ReadOnlyModelViewSet
@api_view(["GET"])
def book_summary(request):
    pass
class BookViewSet(ReadOnlyModelViewSet):
    pass
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, ep := range c.Endpoints {
		got[epKey(ep)] = true
	}
	for _, want := range []string{"GET /api/books", "GET /api/books/{pk}", "GET /api/summary"} {
		if !got[want] {
			t.Fatalf("missing %s in %v", want, keys(c.Endpoints))
		}
	}
	for _, ep := range c.Endpoints {
		if epKey(ep) == "GET /api/books/{pk}" {
			if len(ep.Parameters) != 1 || ep.Parameters[0].Name != "pk" || ep.Parameters[0].In != "path" || !ep.Parameters[0].Required {
				t.Fatalf("expected path param pk for /api/books/{pk}, got %+v", ep.Parameters)
			}
		}
	}
}

func TestDjangoExplicitTypedPathParam(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `
from django.urls import path
from . import views
urlpatterns = [path("api/v1/books/<int:pk>/", views.book_detail)]
`)
	write(t, dir, "views.py", `
from rest_framework.decorators import api_view
@api_view(["GET"])
def book_detail(request, pk):
    pass
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("expected 1 endpoint, got %+v", c.Endpoints)
	}
	params := c.Endpoints[0].Parameters
	if len(params) != 1 || params[0].Name != "pk" || params[0].In != "path" || !params[0].Required || params[0].Schema.Type != "integer" {
		t.Fatalf("expected integer path param pk, got %+v", params)
	}
}

func TestNestedIncludesPreserveAliasesAndRouterTypes(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "z.py", `urlpatterns = [
    path("v1/", include("c")),
    path("v2/", include("c")),
]`)
	write(t, dir, "c.py", `urlpatterns = [path("orgs/<int:org_id>/", include("b"))]`)
	write(t, dir, "b.py", `urlpatterns = [re_path(r"^groups/(?P<group_id>\d+)/", include("a"))]`)
	write(t, dir, "a.py", `router.register("books", views.BookViewSet)
urlpatterns = [
    path("summary/", views.summary),
    path("stats/", views.summary),
    path("stores/<int:store_id>/", include(router.urls)),
]`)
	write(t, dir, "views.py", `@api_view(["GET"])
def summary(request):
    pass
class BookViewSet(ReadOnlyModelViewSet):
    pass`)
	write(t, dir, "other.py", `urlpatterns = [path("unrelated/", views.summary)]`)
	for _, changed := range []string{"", "z.py", "a.py", "views.py"} {
		var c *ir.Contract
		var err error
		if changed == "" {
			c, err = New().Parse(dir)
		} else {
			c, err = New().ParseChanged(dir, []string{changed})
		}
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{}
		for _, version := range []string{"v1", "v2"} {
			base := "/" + version + "/orgs/{org_id}/groups/{group_id}"
			want[base+"/summary"] = 2
			want[base+"/stats"] = 2
			want[base+"/stores/{store_id}/books"] = 3
			want[base+"/stores/{store_id}/books/{pk}"] = 4
		}
		if changed == "" || changed == "views.py" {
			want["/unrelated"] = 0
		}
		for _, ep := range c.Endpoints {
			if count, ok := want[ep.Path]; !ok || ep.Method != "GET" || len(ep.Parameters) != count {
				t.Errorf("changed=%q unexpected route or parameters: %+v", changed, ep)
			}
			for _, p := range ep.Parameters {
				if p.Name != "pk" && p.Schema.Type != "integer" {
					t.Errorf("expected integer for %s on %s", p.Name, ep.Path)
				}
			}
			delete(want, ep.Path)
		}
		if len(want) != 0 {
			t.Errorf("changed=%q missing %v", changed, want)
		}
	}
}

func TestEmbeddedDjangoPathParameters(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `urlpatterns = [
    path("v<int:ver>/items/", views.items),
    re_path(r"^api/v(?P<ver>\d+)/", include("files")),
]`)
	write(t, dir, "files.py", `urlpatterns = [path("files/file-<int:fid>/", views.items)]`)
	write(t, dir, "views.py", `@api_view(["GET"])
def items(request):
    pass`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"/v{ver}/items": "ver", "/api/v{ver}/files/file-{fid}": "ver,fid"}
	for _, ep := range c.Endpoints {
		var names []string
		for _, p := range ep.Parameters {
			if p.In != "path" || !p.Required || p.Schema.Type != "integer" {
				t.Errorf("incorrect parameter on %s: %+v", ep.Path, p)
			}
			names = append(names, p.Name)
		}
		if expected, ok := want[ep.Path]; !ok || expected != strings.Join(names, ",") {
			t.Errorf("unexpected route %s with parameters %v", ep.Path, names)
		}
		delete(want, ep.Path)
	}
	if len(want) != 0 {
		t.Errorf("missing routes: %v", want)
	}
}

func TestDjangoRePathNamedGroups(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `
from django.urls import path, re_path
from . import views
urlpatterns = [
    path("articles/", views.list_articles),
    re_path(r"^articles/(?P<slug>[-\w]+)/$", views.article_detail),
    re_path(r"^legacy/(?P<pk>\d+)$", views.legacy_detail),
]
`)
	write(t, dir, "views.py", `
from rest_framework.decorators import api_view
@api_view(["GET"])
def list_articles(request):
    pass
@api_view(["GET"])
def article_detail(request, slug):
    pass
@api_view(["GET"])
def legacy_detail(request, pk):
    pass
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]ir.Endpoint{}
	for _, ep := range c.Endpoints {
		byKey[epKey(ep)] = ep
	}
	for _, want := range []string{"GET /articles", "GET /articles/{slug}", "GET /legacy/{pk}"} {
		if _, ok := byKey[want]; !ok {
			t.Fatalf("missing %s in %v", want, keys(c.Endpoints))
		}
	}
	slugParams := byKey["GET /articles/{slug}"].Parameters
	if len(slugParams) != 1 || slugParams[0].Name != "slug" || slugParams[0].Schema.Type != "string" {
		t.Fatalf("expected string path param slug, got %+v", slugParams)
	}
	pkParams := byKey["GET /legacy/{pk}"].Parameters
	if len(pkParams) != 1 || pkParams[0].Name != "pk" || pkParams[0].Schema.Type != "integer" {
		t.Fatalf("expected integer path param pk, got %+v", pkParams)
	}
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := osWrite(dir, name, body); err != nil {
		t.Fatal(err)
	}
}

func osWrite(dir, name, body string) error {
	return os.WriteFile(filepath.Join(dir, name), []byte(body), 0644)
}

func epKey(ep ir.Endpoint) string {
	return strings.ToUpper(ep.Method) + " " + ir.NormalizeHTTPPath(ep.Path)
}

func keys(eps []ir.Endpoint) []string {
	var out []string
	for _, ep := range eps {
		out = append(out, epKey(ep))
	}
	return out
}

func TestRouterUsesImplementedViewSetActions(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `router = DefaultRouter()
router.register("books", views.BookViewSet, basename="book")
router.register("notes", views.NoteViewSet, basename="note")
router.register("empty", views.EmptyViewSet, basename="empty")
urlpatterns = [path("api/", include(router.urls))]`)
	write(t, dir, "views.py", `class BookViewSet(viewsets.ViewSet):
    def list(self, request): pass
    def retrieve(self, request, pk=None): pass
    @action(detail=True, methods=["post"])  # publish this book
    def publish(self, request, pk=None): pass
    @decorators.action(
        detail=False, url_path="recent-items",
    )
    def recent(self, request): pass

class NoteViewSet(mixins.CreateModelMixin, mixins.UpdateModelMixin,
                  viewsets.GenericViewSet):
    def destroy(self, request, pk=None): pass

class EmptyViewSet(viewsets.ViewSet):
    def helper(self):
        def create(): pass

def update(request): pass`)
	for _, changed := range []string{"", "views.py"} {
		c, err := New().Parse(dir)
		if changed != "" {
			c, err = New().ParseChanged(dir, []string{changed})
		}
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{"GET /api/books": true, "GET /api/books/{pk}": true, "POST /api/books/{pk}/publish": true, "GET /api/books/recent-items": true, "POST /api/notes": true, "PUT /api/notes/{pk}": true, "PATCH /api/notes/{pk}": true, "DELETE /api/notes/{pk}": true}
		for _, ep := range c.Endpoints {
			if !want[epKey(ep)] {
				t.Errorf("unexpected %s", epKey(ep))
			}
			if ep.MethodName == "publish" && (len(ep.Parameters) != 1 || ep.Parameters[0].Name != "pk" || !ep.Parameters[0].Required) {
				t.Errorf("bad detail params: %+v", ep)
			}
			delete(want, epKey(ep))
		}
		if len(want) != 0 {
			t.Errorf("missing %v", want)
		}
	}
}

func TestRouterStandardActionCounts(t *testing.T) {
	for _, tc := range []struct {
		base  string
		count int
	}{
		{"ViewSet", 2}, {"ReadOnlyModelViewSet", 2}, {"ModelViewSet", 6},
	} {
		t.Run(tc.base, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "urls.py", `class BookViewSet(viewsets.`+tc.base+`):
    def list(self,request): pass
    def retrieve(self,request,pk=None): pass
router.register("books",BookViewSet,basename="book")
urlpatterns=[path("api/",include(router.urls))]`)
			c, err := New().Parse(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(c.Endpoints) != tc.count {
				t.Fatalf("got %v, want %d actions", keys(c.Endpoints), tc.count)
			}
			for _, ep := range c.Endpoints {
				if tc.count == 2 && ep.Method != "GET" {
					t.Errorf("unexpected %s", epKey(ep))
				}
			}
		})
	}
}

func TestInheritedRouterActionsAndLookup(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "base.py", `from rest_framework import viewsets, mixins
class BaseVS(viewsets.ModelViewSet):
    lookup_field = "slug"
    @action(detail=True, methods=["post"])
    def publish(self, request): pass
    @action(detail=False)
    def removed(self, request): pass
class ListBase(mixins.ListModelMixin, viewsets.GenericViewSet): pass
class Plain(viewsets.ViewSet):
    def list(self, request): pass`)
	write(t, dir, "views.py", `from .base import BaseVS as Parent, ListBase, Plain
class Interim(Parent): pass
class BookViewSet(Interim):
    lookup_url_kwarg="book_code"
    def removed(self, request): pass
class NoteViewSet(ListBase):
    lookup_field = "slug"
    def retrieve(self, request): pass
class Basic(Plain):
    def retrieve(self, request): pass
class Other(viewsets.ReadOnlyModelViewSet): pass
class Cyclic(Loop): pass
class Loop(Cyclic): pass`)
	write(t, dir, "urls.py", `from . import views
router.register("books", views.BookViewSet)
router.register("notes", views.NoteViewSet)
router.register("basic", views.Basic)
router.register("other", views.Other)
router.register("cycle", views.Cyclic)
urlpatterns=[path("api/",include(router.urls))]`)
	for _, full := range []bool{true, false} {
		var c *ir.Contract
		var err error
		if full {
			c, err = New().Parse(dir)
		} else {
			c, err = New().ParseChanged(dir, []string{"base.py"})
		}
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{"GET /api/books": true, "POST /api/books": true, "GET /api/books/{book_code}": true, "PUT /api/books/{book_code}": true, "PATCH /api/books/{book_code}": true, "DELETE /api/books/{book_code}": true, "POST /api/books/{book_code}/publish": true, "GET /api/notes": true, "GET /api/notes/{slug}": true, "GET /api/basic": true, "GET /api/basic/{pk}": true}
		if full {
			want["GET /api/other"] = true
			want["GET /api/other/{pk}"] = true
		}
		for _, ep := range c.Endpoints {
			if !want[epKey(ep)] {
				t.Errorf("unexpected route %s", epKey(ep))
			}
			if names := ir.PathParamNames(ep.Path); len(names) > 0 && (len(ep.Parameters) != 1 || ep.Parameters[0].Name != names[0] || !ep.Parameters[0].Required) {
				t.Errorf("invalid lookup parameter %+v", ep)
			}
			delete(want, epKey(ep))
		}
		if len(want) > 0 {
			t.Errorf("full=%v missing %v", full, want)
		}
	}
}

func TestViewSetSiblingOverrides(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `class Parent(viewsets.ReadOnlyModelViewSet):
    lookup_field = 'slug'
    @action(detail=True)
    def log(self, request): pass
class A(Parent):
    lookup_field='isbn'
    @action(detail=True, methods=['post'],url_path='history')
    def log(self, request): pass
class B(Parent): pass
router.register("a", A)
router.register("b", B)`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(keys(c.Endpoints), "|"); got != "GET /a|GET /a/{isbn}|POST /a/{isbn}/history|GET /b|GET /b/{slug}|GET /b/{slug}/log" {
		t.Fatal(got)
	}
}

func TestRouterHTTPMethodNames(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "views.py", `class Base(viewsets.ModelViewSet):
    http_method_names = [
        "get",
        "post", # writes
    ]
    @action(detail=True, methods=["get","post","put"])
    def publish(self,request): pass
class Books(Base): pass
class OnlyDelete(Base):
    http_method_names = ("delete",)
class Empty(Base):
    http_method_names = []
class Dynamic(viewsets.ReadOnlyModelViewSet):
    http_method_names = CONFIGURED_METHODS
class Mixed(viewsets.ModelViewSet):
    http_method_names = ["get", EXTRA_METHOD]
`)
	write(t, dir, "urls.py", `from . import views
router.register("books",views.Books)
router.register("del",views.OnlyDelete)
router.register("none",views.Empty)
router.register("dynamic",views.Dynamic)
router.register("mixed",views.Mixed)`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"GET /books": true, "POST /books": true, "GET /books/{pk}": true,
		"GET /books/{pk}/publish": true, "POST /books/{pk}/publish": true,
		"DELETE /del/{pk}": true, "GET /dynamic": true, "GET /dynamic/{pk}": true,
	}
	for _, key := range []string{"GET /mixed", "POST /mixed", "GET /mixed/{pk}", "PUT /mixed/{pk}", "PATCH /mixed/{pk}", "DELETE /mixed/{pk}"} {
		want[key] = true
	}
	for _, ep := range c.Endpoints {
		if !want[epKey(ep)] {
			t.Errorf("unexpected %s", epKey(ep))
		}
		delete(want, epKey(ep))
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
}

func TestGenericViewsAndSerializerDirections(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `from django.urls import path
from . import views
router.register("extra", views.Extra)
urlpatterns = [
 path("lib/", views.Books.as_view()),
 path("lib/<int:pk>/", views.Book.as_view()),
 path("only/", views.Only.as_view()),
 path("none/", views.NoHandler.as_view()),
 path("limited/", views.Limited.as_view())
]`)
	write(t, dir, "views.py", `from rest_framework import generics, mixins, viewsets
from rest_framework.generics import ListCreateAPIView as Collection
class Books(Collection):
    serializer_class = BookSerializer
    def get(self, request): pass
class Book(generics.RetrieveUpdateDestroyAPIView):
    serializer_class = serializers.BookSerializer
class Only(generics.ListAPIView):
    pass
class Limited(Books):
    http_method_names = ["post"]
class NoHandler(mixins.ListModelMixin, generics.GenericAPIView):
    pass
class Extra(viewsets.ModelViewSet):
    serializer_class = BookSerializer
    http_method_names = ["get", "post"]`)
	write(t, dir, "serializers.py", `class BookSerializer(serializers.Serializer):
    id = serializers.IntegerField(read_only=True)
    secret = serializers.CharField(
        write_only = True,
    )
    title = serializers.CharField(required=True)`)
	for _, inc := range []bool{false, true} {
		c, err := New().Parse(dir)
		if inc {
			c, err = New().ParseChanged(dir, []string{filepath.Join(dir, "serializers.py")})
		}
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{"GET /lib": true, "POST /lib": true, "GET /lib/{pk}": true, "PUT /lib/{pk}": true, "PATCH /lib/{pk}": true, "DELETE /lib/{pk}": true, "POST /limited": true, "GET /extra": true, "GET /extra/{pk}": true, "POST /extra": true}
		if !inc {
			want["GET /only"] = true
		}
		for _, ep := range c.Endpoints {
			if !want[epKey(ep)] {
				t.Errorf("unexpected %s", epKey(ep))
			}
			delete(want, epKey(ep))
			if ep.Path == "/only" || ep.Method == "DELETE" {
				continue
			}
			if ep.Method != "GET" {
				b := ep.RequestBody
				if b == nil || b.Properties["id"] != nil || b.Properties["secret"] == nil || b.Properties["title"] == nil {
					t.Errorf("input %s %+v", epKey(ep), b)
				}
			}
			code := "200"
			if ep.Method == "POST" {
				code = "201"
			}
			s := ep.Responses[code]
			if ep.Method == "GET" && (ep.Path == "/lib" || ep.Path == "/extra") {
				if s == nil || s.Type != "array" {
					t.Errorf("expected list %s", epKey(ep))
					continue
				}
				s = s.Items
			}
			if s == nil || s.Properties["id"] == nil || s.Properties["secret"] != nil || s.Properties["title"] == nil {
				t.Errorf("response %s %+v", epKey(ep), s)
			}
		}
		if len(want) > 0 {
			t.Errorf("incremental=%v missing %v", inc, want)
		}
	}
}

func TestPositionalCaptures(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `@api_view(["GET"])
def num(request, n, slug):
    pass
@api_view(["GET"])
def other(request, *args): pass
urlpatterns = [
    re_path(r"^num/(\d+)/([a-z-]+)/$", num),
    re_path(r"^other/(\d+)/$", other),
    re_path(r"^named/(?P<year>\d{4})/$", other),
]`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"/num/{n}/{slug}": 2, "/other/{arg1}": 1, "/named/{year}": 1}
	for _, ep := range c.Endpoints {
		if want[ep.Path] == 0 || len(ep.Parameters) != want[ep.Path] {
			t.Errorf("unexpected %+v", ep)
		}
		for _, p := range ep.Parameters {
			if p.In != "path" || !p.Required || !strings.Contains(ep.Path, "{"+p.Name+"}") || (p.Name != "year" && p.Schema.Type != "string") {
				t.Errorf("parameter %+v", p)
			}
		}
		delete(want, ep.Path)
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
}

func TestListFieldsAndOptionalGroups(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `class Sample(serializers.Serializer):
    tags=serializers.ListField(child=serializers.CharField(), required=True)
    ids=serializers.ListField(
        child=serializers.IntegerField(),
        allow_null=True,
    )
    matrix=serializers.ListField(child=serializers.ListField(child=serializers.IntegerField()))
    flags=serializers.ListField(child=BooleanField(), write_only=True)
class Create(generics.CreateAPIView):
    serializer_class=Sample
@api_view(["GET"])
def opt(request, key): pass
urlpatterns=[
    path("lists/",Create.as_view()),
    re_path(r"^opt/(?:v1/)?x/$",opt),
    re_path(r"^multi/(?:v1/)?(?:private/)?(?P<key>\d+)/$", opt)
]`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"/lists": true, "/opt/x": true, "/opt/v1/x": true, "/multi/{key}": true, "/multi/private/{key}": true, "/multi/v1/{key}": true, "/multi/v1/private/{key}": true}
	for _, ep := range c.Endpoints {
		if !want[ep.Path] {
			t.Errorf("unexpected %s", ep.Path)
		}
		delete(want, ep.Path)
		if ep.Path != "/lists" {
			continue
		}
		if ep.RequestBody == nil {
			t.Fatal("missing body")
		}
		ps := ep.RequestBody.Properties
		for k, typ := range map[string]string{"tags": "string", "ids": "integer", "matrix": "array", "flags": "boolean"} {
			v := ps[k]
			if v == nil || v.Type != "array" || v.Items == nil || v.Items.Type != typ {
				t.Errorf("bad %s: %+v", k, v)
			}
		}
		if ps["tags"] == nil || !ps["tags"].Required || ps["ids"] == nil || !ps["ids"].Nullable {
			t.Errorf("field metadata %v", ps)
		}
		if out := ep.Responses["201"]; out == nil || out.Properties["flags"] != nil {
			t.Error("write_only leaked")
		}
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
}
