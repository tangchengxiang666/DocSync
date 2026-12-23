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