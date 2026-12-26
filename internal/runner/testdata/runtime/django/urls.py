from django.urls import path
from rest_framework import serializers, generics
from rest_framework.decorators import api_view
from rest_framework.response import Response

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

urlpatterns = [
    # path("obsolete/", info),
    path("create/", Create.as_view()),
    path("info/", info)
]
