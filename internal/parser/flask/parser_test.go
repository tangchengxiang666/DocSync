package flask

import (
	"os"
	"path/filepath"
	"testing"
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
