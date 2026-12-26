from django.urls import path,re_path
from rest_framework import serializers,generics
from rest_framework.decorators import api_view
class ChildSerializer(serializers.Serializer):
    a = serializers.CharField()
    b = serializers.IntegerField()
class ParentSerializer(serializers.Serializer):
    title = serializers.CharField()
    kids = ChildSerializer(many=True)
    children = serializers.ListSerializer(child=ChildSerializer())
    owner = serializers.HiddenField(default="me")
class Create(generics.ListCreateAPIView):
    serializer_class = ParentSerializer
@api_view(["GET"])
def opt(request,*args,**kwargs):pass
urlpatterns=[
    path("add/",Create.as_view()),
    re_path(r"^num/(?:\d{2}|ab)/x/$",opt),
    re_path(r"^a/(?:\d+)/x/$",opt),
    re_path(r"^w/(?:\w+)/x/$",opt),
    re_path(r"^b/(?:[0-9]+)/x/$",opt),
    re_path(r"^mixed/(?:v1|\d+)/x/$",opt),
    re_path(r"^dot/(?:a\.b)/x/$",opt),
    re_path(r"^rep/(?:ab){2}/u/$",opt),
    re_path(r"^f/(?:ab){1,3}/x/$",opt),
    re_path(r"^cls/[ab]/y/$",opt),
    re_path(r"^rng/[a-c]/q/$",opt),
    re_path(r"^qmark/colou?r/v/$",opt),
    re_path(r"^slash/a\/b/w/$",opt),
    re_path(r"^ok/(?:v1/)?x/$",opt)]
