package flask

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestFlaskParser(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "users.py"), []byte(`
from flask import Blueprint, request, jsonify

users_bp = Blueprint('users', __name__, url_prefix='/api/users')

@users_bp.route('/<int:user_id>', methods=['GET'])
def get_user(user_id):
    """获取用户信息"""
    detail = request.args.get('detail')
    return jsonify(id=user_id)

@users_bp.post('')
def create_user():
    """创建用户"""
    data = request.get_json()
    name = data.get('username')
    return jsonify(name=name)
`), 0o644)

	c, err := New().Parse(dir)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(c.Endpoints) != 2 {
		t.Fatalf("expected 2 endpoints, got %d (%+v)", len(c.Endpoints), c.Endpoints)
	}
	for _, ep := range c.Endpoints {
		switch ep.Method + " " + ep.Path {
		case "GET /api/users/{user_id}":
			if ep.Summary != "获取用户信息" {
				t.Errorf("expected summary, got %q", ep.Summary)
			}
			if len(ep.Parameters) != 2 || ep.Parameters[0].Schema.Type != "integer" {
				t.Errorf("expected int path param + query param, got %+v", ep.Parameters)
			}
		case "POST /api/users":
			if ep.RequestBody == nil || ep.RequestBody.Properties["username"] == nil {
				t.Errorf("expected username in requestBody, got %+v", ep.RequestBody)
			}
		default:
			t.Fatalf("unexpected endpoint %s %s", ep.Method, ep.Path)
		}
	}
}

func TestFlaskResponseFieldsAndOpaqueFallback(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "tasks.py"), []byte(`
from flask import Blueprint, jsonify

bp = Blueprint('tasks', __name__, url_prefix='/flask/tasks')

@bp.get('/<int:task_id>')
def get_task(task_id):
    return jsonify(id=task_id, title='demo')

@bp.get('/dynamic')
def get_dynamic():
    return build_response()
`), 0o644)

	code, err := New().Parse(dir)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	doc := &ir.Contract{
		Endpoints: []ir.Endpoint{
			{
				Method: "GET",
				Path:   "/flask/tasks/{task_id}",
				Parameters: []ir.Parameter{
					{Name: "task_id", In: "path", Required: true, Schema: &ir.Schema{Type: "integer"}},
				},
				Responses: map[string]*ir.Schema{
					"200": {
						Type: "object",
						Properties: map[string]*ir.Schema{
							"id":    {Type: "integer"},
							"title": {Type: "string"},
						},
					},
				},
			},
			{
				Method:    "GET",
				Path:      "/flask/tasks/dynamic",
				Responses: map[string]*ir.Schema{}, // bodyless 200 (only description in OpenAPI)
			},
		},
	}
	rep := diff.Compare(code, doc)
	if rep.DriftedEndpoints != 0 {
		t.Fatalf("expected 0 drifts for Flask response extraction and opaque fallback, got %+v", rep.Endpoints)
	}
}

func TestFlaskAddURLRuleAndMethodView(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "app.py"), []byte(`
from flask import Flask, Blueprint, jsonify, request
from flask.views import MethodView

app = Flask(__name__)
bp = Blueprint("api", __name__, url_prefix="/api")

def health():
    return jsonify(status="ok")

class UserAPI(MethodView):
    def get(self):
        page = request.args.get("page")
        return jsonify(users=[], page=page)

    def post(self):
        name = request.get_json().get("name")
        return jsonify(name=name)

app.add_url_rule("/health", view_func=health, methods=["GET"])
app.add_url_rule("/users", view_func=UserAPI.as_view("user_api"))

user_view = UserAPI.as_view("bp_user_api")
bp.add_url_rule("/members/<int:uid>", view_func=user_view, methods=["GET"])
`), 0o644)

	c, err := New().Parse(dir)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	byKey := map[string]ir.Endpoint{}
	for _, ep := range c.Endpoints {
		byKey[ep.Method+" "+ep.Path] = ep
	}
	for _, want := range []string{"GET /health", "GET /users", "POST /users", "GET /api/members/{uid}"} {
		if _, ok := byKey[want]; !ok {
			t.Fatalf("missing %s in %v", want, byKey)
		}
	}
	if byKey["POST /users"].RequestBody == nil || byKey["POST /users"].RequestBody.Properties["name"] == nil {
		t.Fatalf("expected POST /users requestBody.name, got %+v", byKey["POST /users"].RequestBody)
	}
	if len(byKey["GET /api/members/{uid}"].Parameters) == 0 || byKey["GET /api/members/{uid}"].Parameters[0].Schema.Type != "integer" {
		t.Fatalf("expected integer path param uid, got %+v", byKey["GET /api/members/{uid}"].Parameters)
	}
}

func TestNestedBlueprintPrefixes(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"app.py": `from api import api
app.register_blueprint(api)
app.register_blueprint(api, name="other", url_prefix="/root")`,
		"api.py": `from .views import v1 as child
api = Blueprint("api", __name__, url_prefix="/api")
api.register_blueprint(child)`,
		"views.py": `v1 = Blueprint("v1", __name__, url_prefix="/v1")
@v1.get("/users/<int:uid>")
def user(uid): pass
v1.add_url_rule("/health", view_func=health)`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, changed := range []string{"", "app.py", "api.py", "views.py"} {
		c, err := New().Parse(dir)
		if changed != "" {
			c, err = New().ParseChanged(dir, []string{changed})
		}
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"/api/v1/health", "/api/v1/users/{uid}", "/root/v1/health", "/root/v1/users/{uid}"}
		if len(c.Endpoints) != len(want) {
			t.Fatalf("%q: got %+v, want %v", changed, c.Endpoints, want)
		}
		for i, ep := range c.Endpoints {
			if ep.Path != want[i] {
				t.Errorf("got %s, want %s", ep.Path, want[i])
			}
			if i%2 == 1 && (len(ep.Parameters) != 1 || ep.Parameters[0].Schema.Type != "integer") {
				t.Fatalf("lost typed parameter: %+v", ep)
			}
		}
	}
}

func TestNestedBlueprintOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.py"), []byte(`parent = Blueprint("parent", __name__, url_prefix="/api")
child = Blueprint("child", __name__, url_prefix="/v1")
@child.get("/users")
def users(): pass
parent.register_blueprint(child, url_prefix="/v2")
app.register_blueprint(parent, url_prefix="/root")`), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].Path != "/root/v2/users" {
		t.Fatalf("got %+v", c.Endpoints)
	}
}

func TestParameterizedConverters(t *testing.T) {
	for raw, want := range map[string]string{"string(length=2)": "string", "string(minlength=2)": "string", "string(maxlength=4)": "string", "any(a, b)": "string", "int(min=1)": "integer", "float(min=1.0)": "number"} {
		path, ps := convertFlaskPath("/x/<" + raw + ":code>")
		if path != "/x/{code}" || len(ps) != 1 || ps[0].Name != "code" || ps[0].In != "path" || !ps[0].Required || ps[0].Schema.Type != want {
			t.Errorf("%s: %s %+v", raw, path, ps)
		}
	}
}

func TestQuotedConvertersAndViewMethods(t *testing.T) {
	dir := t.TempDir()
	src := `@app.get(
    "/q/<any('a', 'b'):x>"
)
def q(x): pass
@app.route("/dq/<any(\"a\", \"b\"):y>",methods=["PATCH"])
def dq(y): pass
class MV(MethodView):
    methods = ["GET", "POST", "PUT"]
    def get(self): pass
    def post(self): pass
    def delete(self): pass
app.add_url_rule("/mv",view_func=MV.as_view("mv"))
app.add_url_rule('/override',view_func=MV.as_view("other"),methods=['DELETE'])
app.add_url_rule("/also/<any('a', 'b'):x>",view_func=q)
`
	if err := os.WriteFile(filepath.Join(dir, "app.py"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"GET /q/{x}": 1, "PATCH /dq/{y}": 1, "GET /also/{x}": 1, "GET /mv": 0, "POST /mv": 0, "DELETE /override": 0}
	for _, ep := range c.Endpoints {
		key := ep.Method + " " + ep.Path
		if ep.Path == "/q/{x}" && ep.MethodName != "q" {
			t.Errorf("lost handler: %+v", ep)
		}
		n, ok := want[key]
		if !ok || len(ep.Parameters) != n || n > 0 && (!ep.Parameters[0].Required || ep.Parameters[0].In != "path") {
			t.Errorf("unexpected %+v", ep)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Errorf("missing %v", want)
	}
}
