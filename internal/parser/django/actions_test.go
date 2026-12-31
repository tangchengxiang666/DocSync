package django

import (
	"path/filepath"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestPlainSerializerOnlyInfersFrameworkResponses(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "serializers.py", `class BookSerializer(serializers.Serializer):
    name = serializers.CharField()
    qty = serializers.IntegerField()
`)
	write(t, dir, "views.py", `from rest_framework import generics, mixins, viewsets
from .serializers import BookSerializer
class Custom(generics.ListCreateAPIView):
    serializer_class = BookSerializer
    def get(self, request):
        return make_custom_result()
class ReadOnly(viewsets.ReadOnlyModelViewSet):
    serializer_class = BookSerializer
class CreateOnly(mixins.CreateModelMixin, viewsets.GenericViewSet):
    serializer_class = BookSerializer
class Detail(generics.RetrieveUpdateDestroyAPIView):
    serializer_class = BookSerializer
`)
	write(t, dir, "urls.py", `router = DefaultRouter()
router.register("books",views.ReadOnly,basename="books")
router.register("create",views.CreateOnly,basename="create")
urlpatterns = [path("custom/",views.Custom.as_view()),path("detail/<int:pk>/",views.Detail.as_view()),path("api/",include(router.urls))]`)
	c, err := New().ParseChanged(dir, []string{filepath.Join(dir, "serializers.py")})
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 9 {
		t.Fatalf("unexpected endpoints: %v", keys(c.Endpoints))
	}
	for _, ep := range c.Endpoints {
		if ep.Method == "GET" && ep.Path == "/custom" {
			if len(ep.Responses) > 0 {
				t.Error("custom handler inherited a list response")
			}
			continue
		}
		if ep.Method == "DELETE" {
			if body, ok := ep.Responses["204"]; !ok || body != nil {
				t.Errorf("expected 204: %v", ep.Responses)
			}
			continue
		}
		status := "200"
		if ep.Method == "POST" {
			status = "201"
		}
		body := ep.Responses[status]
		if ep.Method == "GET" && ep.Path == "/api/books" {
			if body == nil || body.Type != "array" {
				t.Fatalf("expected list: %+v", body)
			}
			body = body.Items
		}
		if body == nil || body.Properties["name"] == nil || body.Properties["qty"] == nil {
			t.Errorf("missing plain serializer for %s %s: %+v", ep.Method, ep.Path, body)
		}
	}
}

func TestActionContractsDoNotInheritCRUDDefaults(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "urls.py", `router = DefaultRouter()
router.register("books", views.Books, basename="books")
urlpatterns = [path("api/", include(router.urls))]`)
	write(t, dir, "serializers.py", `class ApprovalSerializer(serializers.Serializer):
    approved = serializers.BooleanField()
    note = serializers.CharField(write_only=True, required=False)
`)
	write(t, dir, "views.py", `class BookSerializer(serializers.Serializer):
    title = serializers.CharField()
    id = serializers.IntegerField(read_only=True)
class Base(viewsets.ModelViewSet):
    @action(detail=False)
    def featured(self, request):
        return Response([])
class Books(Base):
    serializer_class = BookSerializer
    @action(detail=False, methods=["post"])
    def publish(self, request):
        text = "request.data and return Response([], status=201)"
        # return Response(request.data)
        return Response({})
    @action(detail=True, methods=["post"])
    def archive(self,request,pk=None): return Response(status=status.HTTP_204_NO_CONTENT)
    @action(detail=False)
    def stats(self,request):
        return Response({"count": 3, "ready": True}, 200)
    @action(
        methods=["post"], detail=False, serializer_class=ApprovalSerializer
    )
    def approve(self, request):
        s = self.get_serializer(data=request.data)
        return Response(s.data, status=status.HTTP_202_ACCEPTED)
    @action(detail=False)
    def approvals(self,request):
        return Response(data=ApprovalSerializer(rows, many=True).data)
    @action(detail=False, methods=['post'])
    def checked(self,request):
        s = self.get_serializer(data=request.data)
        return Response({"received":True})
    @action(detail=False, methods=['post'])
    def echo(self,request):
        label = request.data["label"]
        return Response({"label":label})
`)
	for _, files := range [][]string{nil, {filepath.Join(dir, "serializers.py")}} {
		var c *ir.Contract
		var err error
		if files == nil {
			c, err = New().Parse(dir)
		} else {
			c, err = New().ParseChanged(dir, files)
		}
		if err != nil {
			t.Fatal(err)
		}
		rows := map[string]ir.Endpoint{}
		for _, ep := range c.Endpoints {
			rows[ep.MethodName] = ep
		}
		if len(rows) != 14 {
			t.Fatalf("actions: %v", keys(c.Endpoints))
		}
		if rows["featured"].Responses["200"].Type != "array" || rows["featured"].Responses["200"].Items.Type != "any" {
			t.Error("inherited list")
		}
		if p := rows["publish"]; p.RequestBody != nil || p.Responses["200"].Type != "object" || len(p.Responses["200"].Properties) != 0 {
			t.Errorf("publish: %+v", p)
		}
		if s, ok := rows["archive"].Responses["204"]; !ok || s != nil {
			t.Error("bodyless response")
		}
		if props := rows["stats"].Responses["200"].Properties; props["count"].Type != "integer" || props["ready"].Type != "boolean" {
			t.Errorf("stats: %v", props)
		}
		approve := rows["approve"]
		if !approve.RequestBody.Properties["approved"].Required || approve.RequestBody.Properties["note"].Required || approve.Responses["202"].Properties["note"] != nil || rows["approvals"].Responses["200"].Items.Properties["approved"] == nil {
			t.Error("action serializer")
		}
		if rows["checked"].RequestBody.Properties["title"] == nil || rows["checked"].Responses["200"].Properties["received"] == nil || !rows["echo"].RequestBody.Properties["label"].Required {
			t.Error("request usage")
		}
		if rows["list"].Responses["200"].Items.Properties["id"] == nil || rows["create"].RequestBody.Properties["title"] == nil {
			t.Error("standard actions changed")
		}
	}
}
