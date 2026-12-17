package django

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEvalSuiteRequestBody(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"urls.py": `from django.urls import path
from rest_framework.routers import DefaultRouter
from . import views
router = DefaultRouter()
router.register(r'drf/orders', views.OrderViewSet, basename='order')
urlpatterns = [
    path('drf/health/', views.health),
    path('drf/profile/', views.ProfileView.as_view()),
] + router.urls`,
		"views.py": `from rest_framework.decorators import api_view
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

@api_view(['POST'])
def metrics(request):
    pass`,
		"serializers.py": `from rest_framework import serializers
class OrderSerializer(serializers.Serializer):
    sku = serializers.CharField(required=True)
    qty = serializers.IntegerField(allow_null=True)
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range c.Endpoints {
		if ep.Method == "POST" && ep.Path == "/drf/orders" {
			if ep.RequestBody == nil || len(ep.RequestBody.Properties) < 2 {
				t.Fatalf("POST body=%+v", ep.RequestBody)
			}
			return
		}
	}
	t.Fatal("POST /drf/orders not found")
}