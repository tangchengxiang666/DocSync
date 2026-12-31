from django.urls import include, path
from rest_framework import serializers, generics, viewsets
from rest_framework.decorators import action, api_view
from rest_framework.response import Response
from rest_framework.routers import SimpleRouter

class BookSerializer(serializers.Serializer):
    title = serializers.CharField()
    count = serializers.IntegerField(required=False)
    slug = serializers.ReadOnlyField()
    label = serializers.SerializerMethodField()
    secret = serializers.CharField(write_only=True)
    def get_label(self, obj):
        return obj["title"].upper()

class Create(generics.CreateAPIView):
    serializer_class = BookSerializer

@api_view(["HEAD", "OPTIONS"])
def info(request):
    return Response()

class PlainBookSerializer(serializers.Serializer):
    name = serializers.CharField()
    qty = serializers.IntegerField()

    def create(self, validated_data):
        return validated_data

    def update(self, instance, validated_data):
        return {**instance, **validated_data}

class BookList(generics.ListCreateAPIView):
    serializer_class = PlainBookSerializer
    queryset = [{"name": "book", "qty": 2}]

class BookBase(viewsets.ModelViewSet):
    serializer_class = PlainBookSerializer
    queryset = [{"name": "book", "qty": 2}]

    def get_object(self):
        return self.queryset[0]

    def perform_destroy(self, instance):
        pass

class BookViewSet(BookBase):
    @action(detail=False, methods=["get"])
    def recent(self, request):
        return Response([])

    @action(detail=True, methods=["post"])
    def archive(self, request, pk=None):
        return Response({})

router = SimpleRouter()
router.register("books", BookViewSet, basename="book")
urlpatterns = [
    # path("obsolete/", info),
    path("create/", Create.as_view()),
    path("info/", info),
    path("list/", BookList.as_view()),
    path("api/", include(router.urls)),
]
