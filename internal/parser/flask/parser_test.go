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

