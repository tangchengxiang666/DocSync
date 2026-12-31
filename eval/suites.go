package eval

type evalCase struct {
	name           string
	lang           string
	files          map[string]string
	spec           string
	expectedRoutes []string // "METHOD /path"
	expectedDrifts []string // "METHOD /path:changeType:path"
}

func springJavaSuite() evalCase {
	return evalCase{
		name: "Spring Boot (Java · Complex)",
		lang: "spring-boot",
		files: map[string]string{
			"ApiConst.java": `package demo;
public class ApiConst {
    public static final String USERS = "/users";
    public static final String ORDERS = "/orders";
    public static final String CATEGORIES = "/categories";
}`,
			"AdminApi.java": `package demo;
@RestController
@RequestMapping("/api/admin")
public @interface AdminApi {}`,
			"AdminPost.java": `package demo;
@PostMapping
public @interface AdminPost { String value() default ""; }`,
			"Common.java": `package demo;
import java.util.List;
public class CommonResult<T> {
    public Integer code;
    public String msg;
    public T data;
}
public class PageResult<T> {
    public Long total;
    public List<T> list;
}
public class BaseAuditDTO {
    public Long id;
    public String createdAt;
}
public enum OrderStatus {
    PENDING, PAID, SHIPPED, CANCELLED
}`,
			"UserModels.java": `package demo;
import java.util.List;
public class UserVO extends BaseAuditDTO {
    public String username;
    public String email;
    @JsonIgnore
    public String passwordHash;
    private transient String sessionCache;
}
public class CreateUserReq {
    @NotBlank
    @JsonProperty("user_name")
    public String userName;
    @JSONField(name = "mobile_no")
    public String mobileNo;
    public Integer age;
}
public class UpdateUserReq {
    public String email;
    public Boolean active;
}
public class CategoryNode {
    public Long id;
    public String name;
    public List<CategoryNode> children;
}`,
			"OrderModels.java": `package demo;
import java.math.BigDecimal;
public class OrderVO extends BaseAuditDTO {
    public String orderNo;
    public BigDecimal amount;
    public OrderStatus status;
}
public class CreateOrderReq {
    @NotNull
    public Long userId;
    public BigDecimal amount;
}`,
			"UserController.java": `package demo;
import java.util.List;
@AdminApi
public class UserController {
    @GetMapping(ApiConst.USERS + "/{id}")
    public CommonResult<UserVO> getUser(@PathVariable Long id) { return null; }

    @GetMapping(ApiConst.USERS + "/page")
    public CommonResult<PageResult<UserVO>> pageUsers(@RequestParam Integer pageNo, @RequestParam Integer pageSize) { return null; }

    @AdminPost(ApiConst.USERS)
    public CommonResult<Long> createUser(@RequestBody CreateUserReq req) { return null; }

    @PutMapping(ApiConst.USERS + "/{id}")
    public CommonResult<Boolean> updateUser(@PathVariable Long id, @RequestBody UpdateUserReq req) { return null; }

    @DeleteMapping(ApiConst.USERS + "/{id}")
    public CommonResult<Void> deleteUser(@PathVariable Long id) { return null; }

    @PostMapping(ApiConst.USERS + "/avatar")
    public CommonResult<String> uploadAvatar(@RequestPart("file") MultipartFile file) { return null; }

    @GetMapping(ApiConst.USERS + "/export")
    public CommonResult<List<UserVO>> exportUsers(@RequestParam(required = false) String keyword) { return null; }

    @GetMapping(ApiConst.CATEGORIES + "/tree")
    public CommonResult<List<CategoryNode>> categoryTree() { return null; }
}`,
			"OrderController.java": `package demo;
@AdminApi
public class OrderController {
    @GetMapping(ApiConst.ORDERS + "/{id}")
    public CommonResult<OrderVO> getOrder(@PathVariable Long id) { return null; }

    @PostMapping(ApiConst.ORDERS)
    public CommonResult<OrderVO> createOrder(@RequestBody CreateOrderReq req) { return null; }

    @PutMapping(ApiConst.ORDERS + "/{id}/cancel")
    public CommonResult<Boolean> cancelOrder(@PathVariable Long id) { return null; }

    @GetMapping(ApiConst.ORDERS + "/stats")
    public CommonResult<Long> orderStats(@RequestParam String range) { return null; }

    @DeleteMapping(ApiConst.ORDERS + "/{id}")
    public CommonResult<Void> deleteOrder(@PathVariable Long id) { return null; }

    @PatchMapping(ApiConst.ORDERS + "/{id}/status")
    public CommonResult<OrderVO> patchStatus(@PathVariable Long id, @RequestParam OrderStatus status) { return null; }

    @GetMapping(ApiConst.ORDERS + "/recent")
    public CommonResult<PageResult<OrderVO>> recentOrders() { return null; }

    @PostMapping(ApiConst.ORDERS + "/batch-close")
    public CommonResult<Integer> batchClose() { return null; }
}`,
		},
		spec: `{
  "openapi": "3.0.3",
  "info": {"title": "Spring Complex Eval", "version": "1.0"},
  "paths": {
    "/api/admin/users/{id}": {
      "get": {
        "parameters": [
          {"name": "id", "in": "path", "required": true, "schema": {"type": "integer", "format": "int64"}},
          {"name": "Authorization", "in": "header", "required": true, "schema": {"type": "string"}}
        ],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {
          "code": {"type": "integer"}, "msg": {"type": "string"},
          "data": {"type": "object", "properties": {"id": {"type": "integer"}, "createdAt": {"type": "string"}, "username": {"type": "string"}, "email": {"type": "string"}}}
        }}}}}}
      },
      "put": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"email": {"type": "string"}, "active": {"type": "string"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"code": {"type": "integer"}, "msg": {"type": "string"}, "data": {"type": "boolean"}}}}}}}
      },
      "delete": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"code": {"type": "integer"}, "msg": {"type": "string"}, "data": {"type": "object"}}}}}}}
      }
    },
    "/api/admin/users/page": {
      "get": {
        "parameters": [
          {"name": "pageNo", "in": "query", "required": true, "schema": {"type": "integer"}},
          {"name": "pageSize", "in": "query", "required": true, "schema": {"type": "integer"}}
        ],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {
          "code": {"type": "integer"}, "msg": {"type": "string"},
          "data": {"type": "object", "properties": {
            "total": {"type": "integer"},
            "list": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "integer"}, "createdAt": {"type": "string"}, "username": {"type": "string"}, "email": {"type": "string"}}}}
          }}
        }}}}}}
      }
    },
    "/api/admin/users": {
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "required": ["user_name"], "properties": {
          "user_name": {"type": "string"}, "mobile_no": {"type": "string"}, "age": {"type": "string"}
        }}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"code": {"type": "integer"}, "msg": {"type": "string"}, "data": {"type": "integer"}}}}}}}
      }
    },
    "/api/admin/users/avatar": {
      "post": {
        "requestBody": {"content": {"multipart/form-data": {"schema": {"type": "object", "required": ["file"], "properties": {"file": {"type": "string", "format": "binary"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"code": {"type": "integer"}, "msg": {"type": "string"}, "data": {"type": "string"}}}}}}}
      }
    },
    "/api/admin/users/export": {
      "get": {
        "parameters": [{"name": "keyword", "in": "query", "required": false, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {
          "code": {"type": "integer"}, "msg": {"type": "string"},
          "data": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "integer"}, "createdAt": {"type": "string"}, "username": {"type": "string"}, "email": {"type": "string"}}}}
        }}}}}}
      }
    },
    "/api/admin/categories/tree": {
      "get": {
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {
          "code": {"type": "integer"}, "msg": {"type": "string"},
          "data": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "integer"}, "name": {"type": "string"}, "children": {"type": "array", "items": {"type": "object"}}}}}
        }}}}}}
      }
    },
    "/api/admin/orders/{id}": {
      "get": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {
          "code": {"type": "integer"}, "msg": {"type": "string"},
          "data": {"type": "object", "properties": {"id": {"type": "integer"}, "createdAt": {"type": "string"}, "orderNo": {"type": "string"}, "amount": {"type": "number"}, "status": {"type": "string"}}}
        }}}}}}
      },
      "delete": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"code": {"type": "integer"}, "msg": {"type": "string"}, "data": {"type": "object"}}}}}}}
      }
    },
    "/api/admin/orders": {
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"userId": {"type": "integer"}, "amount": {"type": "number"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {
          "code": {"type": "integer"}, "msg": {"type": "string"},
          "data": {"type": "object", "properties": {"id": {"type": "integer"}, "createdAt": {"type": "string"}, "orderNo": {"type": "string"}, "amount": {"type": "number"}, "status": {"type": "string"}}}
        }}}}}}
      }
    },
    "/api/admin/orders/{id}/cancel": {
      "put": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"code": {"type": "integer"}, "msg": {"type": "string"}, "data": {"type": "boolean"}}}}}}}
      }
    },
    "/api/admin/orders/stats": {
      "get": {
        "parameters": [{"name": "range", "in": "query", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"code": {"type": "integer"}, "msg": {"type": "string"}, "data": {"type": "integer"}}}}}}}
      }
    },
    "/api/admin/orders/{id}/status": {
      "patch": {
        "parameters": [
          {"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}},
          {"name": "status", "in": "query", "required": true, "schema": {"type": "string"}}
        ],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {
          "code": {"type": "integer"}, "msg": {"type": "string"},
          "data": {"type": "object", "properties": {"id": {"type": "integer"}, "createdAt": {"type": "string"}, "orderNo": {"type": "string"}, "amount": {"type": "number"}, "status": {"type": "string"}}}
        }}}}}}
      }
    },
    "/api/admin/orders/recent": {
      "get": {
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {
          "code": {"type": "integer"}, "msg": {"type": "string"},
          "data": {"type": "object", "properties": {
            "total": {"type": "integer"},
            "list": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "integer"}, "createdAt": {"type": "string"}, "orderNo": {"type": "string"}, "amount": {"type": "number"}, "status": {"type": "string"}}}}
          }}
        }}}}}}
      }
    },
    "/api/admin/legacy/zombie": {
      "get": {"responses": {"200": {"description": "OK"}}}
    }
  }
}`,
		expectedRoutes: []string{
			"GET /api/admin/users/{id}",
			"GET /api/admin/users/page",
			"POST /api/admin/users",
			"PUT /api/admin/users/{id}",
			"DELETE /api/admin/users/{id}",
			"POST /api/admin/users/avatar",
			"GET /api/admin/users/export",
			"GET /api/admin/categories/tree",
			"GET /api/admin/orders/{id}",
			"POST /api/admin/orders",
			"PUT /api/admin/orders/{id}/cancel",
			"GET /api/admin/orders/stats",
			"DELETE /api/admin/orders/{id}",
			"PATCH /api/admin/orders/{id}/status",
			"GET /api/admin/orders/recent",
			"POST /api/admin/orders/batch-close",
		},
		expectedDrifts: []string{
			"POST /api/admin/users:type_changed:requestBody.age",
			"PUT /api/admin/users/{id}:type_changed:requestBody.active",
			"POST /api/admin/orders:required_changed:requestBody.userId",
			"POST /api/admin/orders/batch-close:missing_in_doc:endpoint",
			"GET /api/admin/legacy/zombie:missing_in_code:endpoint",
		},
	}
}

func springKotlinSuite() evalCase {
	return evalCase{
		name: "Spring Boot (Kotlin · OAS 3.1)",
		lang: "spring-boot",
		files: map[string]string{
			"BookController.kt": `package demo
import org.springframework.web.bind.annotation.*

enum class BookStatus { AVAILABLE, BORROWED }
data class BookDto(val id: Long, val title: String, val price: Double, val status: BookStatus)
data class CreateBookReq(@field:NotBlank val title: String, val price: Double)
data class ReviewDto(val id: Long, val rating: Int, val comment: String?)

@RestController
@RequestMapping("/kt/books")
class BookController {
    @GetMapping
    fun list(@RequestParam(required = false) q: String?): List<BookDto> = TODO()

    @GetMapping("/{id}")
    fun get(@PathVariable id: Long): BookDto = TODO()

    @PostMapping
    fun create(@RequestBody req: CreateBookReq): BookDto = TODO()

    @PutMapping("/{id}")
    fun update(@PathVariable id: Long, @RequestBody req: CreateBookReq): BookDto = TODO()

    @DeleteMapping("/{id}")
    fun delete(@PathVariable id: Long): Unit = TODO()

    @GetMapping("/{id}/reviews")
    fun reviews(@PathVariable id: Long): List<ReviewDto> = TODO()

    @PostMapping("/{id}/borrow")
    fun borrow(@PathVariable id: Long): Boolean = TODO()

    @PostMapping("/{id}/return")
    fun returnBook(@PathVariable id: Long): Boolean = TODO()
}`,
		},
		spec: `{
  "openapi": "3.1.0",
  "info": {"title": "Kotlin Eval", "version": "1.0"},
  "paths": {
    "/kt/books": {
      "get": {
        "parameters": [{"name": "q", "in": "query", "required": false, "schema": {"type": ["string", "null"]}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "integer"}, "title": {"type": "string"}, "price": {"type": "number"}, "status": {"type": "string"}}}}}}}}
      },
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "required": ["title"], "properties": {"title": {"type": "string"}, "price": {"type": "string"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"id": {"type": "integer"}, "title": {"type": "string"}, "price": {"type": "number"}, "status": {"type": "string"}}}}}}}
      }
    },
    "/kt/books/{id}": {
      "get": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"id": {"type": "integer"}, "title": {"type": "string"}, "price": {"type": "number"}, "status": {"type": "string"}}}}}}}
      },
      "put": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "required": ["title"], "properties": {"title": {"type": "string"}, "price": {"type": "number"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "properties": {"id": {"type": "integer"}, "title": {"type": "string"}, "price": {"type": "number"}, "status": {"type": "string"}}}}}}}
      },
      "delete": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK"}}
      }
    },
    "/kt/books/{id}/reviews": {
      "get": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "array", "items": {"type": "object", "properties": {"id": {"type": "integer"}, "rating": {"type": "string"}, "comment": {"type": ["string", "null"]}}}}}}}}
      }
    },
    "/kt/books/{id}/borrow": {
      "post": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "boolean"}}}}}
      }
    }
  }
}`,
		expectedRoutes: []string{
			"GET /kt/books",
			"GET /kt/books/{id}",
			"POST /kt/books",
			"PUT /kt/books/{id}",
			"DELETE /kt/books/{id}",
			"GET /kt/books/{id}/reviews",
			"POST /kt/books/{id}/borrow",
			"POST /kt/books/{id}/return",
		},
		expectedDrifts: []string{
			"POST /kt/books:type_changed:requestBody.price",
			"GET /kt/books/{id}/reviews:type_changed:response.200[].rating",
			"POST /kt/books/{id}/return:missing_in_doc:endpoint",
		},
	}
}

func ginGoSuite() evalCase {
	return evalCase{
		name: "Gin (Go AST)",
		lang: "gin",
		files: map[string]string{
			"main.go": `package main
import "github.com/gin-gonic/gin"

type CreateItemReq struct {
	Title string ` + "`json:\"title\"`" + `
	Count int    ` + "`json:\"count\"`" + `
}
type UpdateItemReq struct {
	Title string ` + "`json:\"title\"`" + `
}
type LoginReq struct {
	Email    string ` + "`json:\"email\"`" + `
	Password string ` + "`json:\"password\"`" + `
}

func listItems(c *gin.Context) {}
func getItem(c *gin.Context) { _ = c.Param("id") }
func createItem(c *gin.Context) { var r CreateItemReq; _ = c.ShouldBindJSON(&r) }
func updateItem(c *gin.Context) { _ = c.Param("id"); var r UpdateItemReq; _ = c.ShouldBindJSON(&r) }
func deleteItem(c *gin.Context) { _ = c.Param("id") }
func listTags(c *gin.Context) {}
func createTag(c *gin.Context) {}
func login(c *gin.Context) { var r LoginReq; _ = c.ShouldBindJSON(&r) }
func logout(c *gin.Context) {}
func health(c *gin.Context) {}

func main() {
	r := gin.Default()
	r.GET("/health", health)
	api := r.Group("/api")
	v1 := api.Group("/v1")
	v1.GET("/items", listItems)
	v1.GET("/items/:id", getItem)
	v1.POST("/items", createItem)
	v1.PUT("/items/:id", updateItem)
	v1.DELETE("/items/:id", deleteItem)
	v1.GET("/tags", listTags)
	v1.POST("/tags", createTag)
	auth := api.Group("/auth")
	auth.POST("/login", login)
	auth.POST("/logout", logout)
}`,
		},
		spec: `{
  "openapi": "3.0.3",
  "info": {"title": "Gin Eval", "version": "1.0"},
  "paths": {
    "/health": {"get": {"responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}}},
    "/api/v1/items": {
      "get": {"responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}},
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"title": {"type": "string"}, "count": {"type": "string"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    },
    "/api/v1/items/{id}": {
      "get": {"parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}},
      "put": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"title": {"type": "string"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      },
      "delete": {"parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}}
    },
    "/api/v1/tags": {
      "get": {"responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}},
      "post": {"responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}}
    },
    "/api/auth/login": {
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"email": {"type": "string"}, "password": {"type": "string"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    }
  }
}`,
		expectedRoutes: []string{
			"GET /health",
			"GET /api/v1/items",
			"GET /api/v1/items/{id}",
			"POST /api/v1/items",
			"PUT /api/v1/items/{id}",
			"DELETE /api/v1/items/{id}",
			"GET /api/v1/tags",
			"POST /api/v1/tags",
			"POST /api/auth/login",
			"POST /api/auth/logout",
		},
		expectedDrifts: []string{
			"POST /api/v1/items:type_changed:requestBody.count",
			"POST /api/auth/logout:missing_in_doc:endpoint",
		},
	}
}

func fastAPISuite() evalCase {
	return evalCase{
		name: "FastAPI (Python · OAS 3.1)",
		lang: "fastapi",
		files: map[string]string{
			"app.py": `from fastapi import FastAPI, APIRouter
from pydantic import BaseModel
from typing import Optional

app = FastAPI()
router = APIRouter(prefix="/py/v1")

class BaseItem(BaseModel):
    id: int

class ItemOut(BaseItem):
    name: str
    note: Optional[str] = None

class CreateItemIn(BaseModel):
    name: str
    price: float

@router.get("/items")
def list_items():
    return []

@router.get("/items/{item_id}")
def get_item(item_id: int) -> ItemOut:
    return ItemOut(id=item_id, name="a")

@router.post("/items")
def create_item(body: CreateItemIn) -> ItemOut:
    return ItemOut(id=1, name=body.name)

@router.put("/items/{item_id}")
def update_item(item_id: int, body: CreateItemIn) -> ItemOut:
    return ItemOut(id=item_id, name=body.name)

@router.delete("/items/{item_id}")
def delete_item(item_id: int):
    return {"ok": True}

@router.get("/health")
def health():
    return {"ok": True}

@router.post("/items/{item_id}/archive")
def archive_item(item_id: int):
    return {"ok": True}

@router.get("/metrics")
def metrics():
    return {"ok": True}

app.include_router(router)
`,
		},
		spec: `{
  "openapi": "3.1.0",
  "info": {"title": "FastAPI Eval", "version": "1.0"},
  "paths": {
    "/py/v1/items": {
      "get": {"responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}},
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "required": ["name", "price"], "properties": {"name": {"type": "string"}, "price": {"type": ["integer", "null"]}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "required": ["id", "name"], "properties": {"id": {"type": "integer"}, "name": {"type": "string"}, "note": {"anyOf": [{"type": "string"}, {"type": "null"}]}}}}}}}
      }
    },
    "/py/v1/items/{item_id}": {
      "get": {
        "parameters": [{"name": "item_id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "required": ["id", "name"], "properties": {"id": {"type": "integer"}, "name": {"type": "string"}, "note": {"anyOf": [{"type": "string"}, {"type": "null"}]}}}}}}}
      },
      "put": {
        "parameters": [{"name": "item_id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "required": ["name", "price"], "properties": {"name": {"type": "string"}, "price": {"type": "number"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "required": ["id", "name"], "properties": {"id": {"type": "integer"}, "name": {"type": "string"}, "note": {"type": ["string", "null"]}}}}}}}
      },
      "delete": {
        "parameters": [{"name": "item_id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    },
    "/py/v1/health": {"get": {"responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}}},
    "/py/v1/items/{item_id}/archive": {
      "post": {
        "parameters": [{"name": "item_id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    }
  }
}`,
		expectedRoutes: []string{
			"GET /py/v1/items",
			"GET /py/v1/items/{item_id}",
			"POST /py/v1/items",
			"PUT /py/v1/items/{item_id}",
			"DELETE /py/v1/items/{item_id}",
			"GET /py/v1/health",
			"POST /py/v1/items/{item_id}/archive",
			"GET /py/v1/metrics",
		},
		expectedDrifts: []string{
			"POST /py/v1/items:type_changed:requestBody.price",
			"GET /py/v1/metrics:missing_in_doc:endpoint",
		},
	}
}

func flaskSuite() evalCase {
	return evalCase{
		name: "Flask (Python Blueprint)",
		lang: "flask",
		files: map[string]string{
			"tasks.py": `from flask import Blueprint, request
bp = Blueprint('tasks', __name__, url_prefix='/flask/tasks')

@bp.get('')
def list_tasks():
    status = request.args.get('status')
    return {}

@bp.route('/<int:task_id>', methods=['GET'])
def get_task(task_id):
    return {}

@bp.post('')
def create_task():
    data = request.get_json()
    title = data.get('title')
    return {}

@bp.put('/<int:task_id>')
def update_task(task_id):
    data = request.get_json()
    title = data.get('title')
    return {}

@bp.delete('/<int:task_id>')
def delete_task(task_id):
    return {}

@bp.post('/<uuid:share_id>/clone')
def clone_task(share_id):
    return {}

@bp.get('/summary')
def summary():
    return {}

@bp.post('/<int:task_id>/complete')
def complete_task(task_id):
    return {}
`,
		},
		spec: `{
  "openapi": "3.0.3",
  "info": {"title": "Flask Eval", "version": "1.0"},
  "paths": {
    "/flask/tasks": {
      "get": {
        "parameters": [{"name": "status", "in": "query", "required": false, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      },
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"title": {"type": "string"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    },
    "/flask/tasks/{task_id}": {
      "get": {
        "parameters": [{"name": "task_id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      },
      "put": {
        "parameters": [{"name": "task_id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "properties": {"title": {"type": "string"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      },
      "delete": {
        "parameters": [{"name": "task_id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    },
    "/flask/tasks/{share_id}/clone": {
      "post": {
        "parameters": [{"name": "share_id", "in": "path", "required": true, "schema": {"type": "string", "format": "uuid"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    },
    "/flask/tasks/summary": {
      "get": {"responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}}
    }
  }
}`,
		expectedRoutes: []string{
			"GET /flask/tasks",
			"GET /flask/tasks/{task_id}",
			"POST /flask/tasks",
			"PUT /flask/tasks/{task_id}",
			"DELETE /flask/tasks/{task_id}",
			"POST /flask/tasks/{share_id}/clone",
			"GET /flask/tasks/summary",
			"POST /flask/tasks/{task_id}/complete",
		},
		expectedDrifts: []string{
			"GET /flask/tasks/{task_id}:type_changed:path.task_id",
			"POST /flask/tasks/{task_id}/complete:missing_in_doc:endpoint",
		},
	}
}

func nestJSSuite() evalCase {
	return evalCase{
		name: "NestJS (TypeScript)",
		lang: "nestjs",
		files: map[string]string{
			"orders.controller.ts": `import { Controller, Get, Post, Put, Delete, Patch, Body, Param, Query } from '@nestjs/common';

export class CreateOrderDto {
  sku: string;
  qty: number;
}
export class OrderDto {
  id: string;
  sku: string;
  qty: number;
}

@Controller('nest/orders')
export class OrdersController {
  @Get()
  list(@Query('status') status?: string): Promise<OrderDto[]> { return null as any; }

  @Get(':id')
  findOne(@Param('id') id: string): Promise<OrderDto> { return null as any; }

  @Post()
  create(@Body() dto: CreateOrderDto): Promise<OrderDto> { return null as any; }

  @Put(':id')
  update(@Param('id') id: string, @Body() dto: CreateOrderDto): Promise<OrderDto> { return null as any; }

  @Delete(':id')
  remove(@Param('id') id: string): Promise<void> { return null as any; }

  @Patch(':id/ship')
  ship(@Param('id') id: string): Promise<OrderDto> { return null as any; }

  @Get('stats/daily')
  dailyStats(): Promise<OrderDto[]> { return null as any; }

  @Post(':id/refund')
  refund(@Param('id') id: string): Promise<OrderDto> { return null as any; }
}
`,
		},
		spec: `{
  "openapi": "3.0.3",
  "info": {"title": "NestJS Eval", "version": "1.0"},
  "paths": {
    "/nest/orders": {
      "get": {
        "parameters": [{"name": "status", "in": "query", "required": false, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "array", "items": {"type": "object", "required": ["id", "sku", "qty"], "properties": {"id": {"type": "string"}, "sku": {"type": "string"}, "qty": {"type": "number"}}}}}}}}
      },
      "post": {
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "required": ["sku", "qty"], "properties": {"sku": {"type": "string"}, "qty": {"type": "string"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "required": ["id", "sku", "qty"], "properties": {"id": {"type": "string"}, "sku": {"type": "string"}, "qty": {"type": "number"}}}}}}}
      }
    },
    "/nest/orders/{id}": {
      "get": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "required": ["id", "sku", "qty"], "properties": {"id": {"type": "string"}, "sku": {"type": "string"}, "qty": {"type": "number"}}}}}}}
      },
      "put": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "requestBody": {"content": {"application/json": {"schema": {"type": "object", "required": ["sku", "qty"], "properties": {"sku": {"type": "string"}, "qty": {"type": "number"}}}}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "required": ["id", "sku", "qty"], "properties": {"id": {"type": "string"}, "sku": {"type": "string"}, "qty": {"type": "number"}}}}}}}
      },
      "delete": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK"}}
      }
    },
    "/nest/orders/{id}/ship": {
      "patch": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object", "required": ["id", "sku", "qty"], "properties": {"id": {"type": "string"}, "sku": {"type": "string"}, "qty": {"type": "number"}}}}}}}
      }
    },
    "/nest/orders/stats/daily": {
      "get": {
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "array", "items": {"type": "object", "required": ["id", "sku", "qty"], "properties": {"id": {"type": "string"}, "sku": {"type": "string"}, "qty": {"type": "number"}}}}}}}}
      }
    }
  }
}`,
		expectedRoutes: []string{
			"GET /nest/orders",
			"GET /nest/orders/{id}",
			"POST /nest/orders",
			"PUT /nest/orders/{id}",
			"DELETE /nest/orders/{id}",
			"PATCH /nest/orders/{id}/ship",
			"GET /nest/orders/stats/daily",
			"POST /nest/orders/{id}/refund",
		},
		expectedDrifts: []string{
			"POST /nest/orders:type_changed:requestBody.qty",
			"POST /nest/orders/{id}/refund:missing_in_doc:endpoint",
		},
	}
}

func djangoDRFSuite() evalCase {
	return evalCase{
		name: "Django REST Framework",
		lang: "django",
		files: map[string]string{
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
		},
		spec: `{
  "openapi": "3.0.3",
  "info": {"title": "DRF Eval", "version": "1.0"},
  "paths": {
    "/drf/health": {"get": {"responses": {"200": {"description": "OK"}}}},
    "/drf/profile": {
      "get": {"responses": {"200": {"description": "OK"}}},
      "put": {"responses": {"200": {"description": "OK"}}}
    },
    "/drf/orders": {
      "get": {"responses": {"200": {"description": "OK"}}},
      "post": {
        "requestBody": {
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["sku"],
                "properties": {
                  "sku": {"type": "string"},
                  "qty": {"type": "string"}
                }
              }
            }
          }
        },
        "responses": {"200": {"description": "OK"}}
      }
    },
    "/drf/orders/{pk}": {
      "parameters": [
        {"name": "pk", "in": "path", "required": true, "schema": {"type": "string"}}
      ],
      "get": {"responses": {"200": {"description": "OK"}}},
      "put": {
        "requestBody": {
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["sku"],
                "properties": {
                  "sku": {"type": "string"},
                  "qty": {"type": "integer", "nullable": true}
                }
              }
            }
          }
        },
        "responses": {"200": {"description": "OK"}}
      },
      "patch": {
        "requestBody": {
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["sku"],
                "properties": {
                  "sku": {"type": "string"},
                  "qty": {"type": "integer", "nullable": true}
                }
              }
            }
          }
        },
        "responses": {"200": {"description": "OK"}}
      },
      "delete": {"responses": {"200": {"description": "OK"}}}
    }
  }
}`,
		expectedRoutes: []string{
			"GET /drf/health",
			"GET /drf/profile",
			"PUT /drf/profile",
			"GET /drf/orders",
			"POST /drf/orders",
			"GET /drf/orders/{pk}",
			"PUT /drf/orders/{pk}",
			"PATCH /drf/orders/{pk}",
			"DELETE /drf/orders/{pk}",
		},
		expectedDrifts: []string{
			"POST /drf/orders:type_changed:requestBody.qty",
			// allow_null permits an explicit null. Only partial_update
			// permits omitting required fields from this serializer.
			"POST /drf/orders:required_changed:requestBody.qty",
			"PUT /drf/orders/{pk}:required_changed:requestBody.qty",
			"PATCH /drf/orders/{pk}:required_changed:requestBody.sku",
			// The fixture documents descriptions only. The standard DRF
			// mixins return serialized orders for all operations but destroy.
			"GET /drf/orders:missing_in_doc:response.200",
			"POST /drf/orders:missing_in_doc:response.201",
			"GET /drf/orders/{pk}:missing_in_doc:response.200",
			"PUT /drf/orders/{pk}:missing_in_doc:response.200",
			"PATCH /drf/orders/{pk}:missing_in_doc:response.200",
		},
	}
}

func aspNetCoreSuite() evalCase {
	return evalCase{
		name: "ASP.NET Core",
		lang: "aspnet",
		files: map[string]string{
			"OrdersController.cs": `using Microsoft.AspNetCore.Mvc;
[ApiController]
[Route("api/[controller]")]
public class OrdersController : ControllerBase
{
    [HttpGet]
    public ActionResult<List<OrderDto>> List([FromQuery] string? status) { return null; }
    [HttpGet("{id:int}")]
    public ActionResult<OrderDto> Get(int id) { return null; }
    [HttpPost]
    public ActionResult<OrderDto> Create([FromBody] CreateOrderDto req) { return null; }
    [HttpPut("{id:int}")]
    public ActionResult<OrderDto> Update(int id, [FromBody] CreateOrderDto req) { return null; }
    [HttpDelete("{id:int}")]
    public ActionResult Delete(int id) { return null; }
    [HttpPatch("{id:int}/ship")]
    public ActionResult<OrderDto> Ship(int id) { return null; }
    [HttpPost("{id:int}/refund")]
    public ActionResult<OrderDto> Refund(int id) { return null; }
}`,
			"Dtos.cs": `using System.ComponentModel.DataAnnotations;
public class OrderDto { public int Id { get; set; } public string Sku { get; set; } public int Qty { get; set; } }
public class CreateOrderDto {
    [Required] public string Sku { get; set; }
    public int? Qty { get; set; }
}`,
		},
		spec: `{
  "openapi": "3.0.3",
  "info": {"title": "ASP.NET Eval", "version": "1.0"},
  "paths": {
    "/api/Orders": {
      "get": {
        "parameters": [{"name": "status", "in": "query", "required": false, "schema": {"type": "string"}}],
        "responses": {
          "200": {
            "description": "OK",
            "content": {
              "application/json": {
                "schema": {
                  "type": "array",
                  "items": {
                    "type": "object",
                    "properties": {
                      "id": {"type": "integer"},
                      "sku": {"type": "string"},
                      "qty": {"type": "integer"}
                    }
                  }
                }
              }
            }
          }
        }
      },
      "post": {
        "requestBody": {
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "properties": {
                  "sku": {"type": "string"},
                  "qty": {"type": "string"}
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "OK",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "id": {"type": "integer"},
                    "sku": {"type": "string"},
                    "qty": {"type": "integer"}
                  }
                }
              }
            }
          }
        }
      }
    },
    "/api/Orders/{id}": {
      "get": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {
          "200": {
            "description": "OK",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "id": {"type": "integer"},
                    "sku": {"type": "string"},
                    "qty": {"type": "integer"}
                  }
                }
              }
            }
          }
        }
      },
      "put": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "requestBody": {
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "properties": {"sku": {"type": "string"}, "qty": {"type": "integer"}}
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "OK",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "id": {"type": "integer"},
                    "sku": {"type": "string"},
                    "qty": {"type": "integer"}
                  }
                }
              }
            }
          }
        }
      },
      "delete": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {"200": {"description": "OK"}}
      }
    },
    "/api/Orders/{id}/ship": {
      "patch": {
        "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "integer"}}],
        "responses": {
          "200": {
            "description": "OK",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "id": {"type": "integer"},
                    "sku": {"type": "string"},
                    "qty": {"type": "integer"}
                  }
                }
              }
            }
          }
        }
      }
    }
  }
}`,
		expectedRoutes: []string{
			"GET /api/Orders",
			"GET /api/Orders/{id}",
			"POST /api/Orders",
			"PUT /api/Orders/{id}",
			"DELETE /api/Orders/{id}",
			"PATCH /api/Orders/{id}/ship",
			"POST /api/Orders/{id}/refund",
		},
		expectedDrifts: []string{
			"POST /api/Orders:type_changed:requestBody.qty",
			"POST /api/Orders/{id}/refund:missing_in_doc:endpoint",
		},
	}
}

func expressSwagger2Suite() evalCase {
	return evalCase{
		name: "Express (TS · Swagger 2.0)",
		lang: "express",
		files: map[string]string{
			"app.ts": `import express from 'express';
import catalogRouter from './catalog';
import cartRouter from './cart';
const app = express();
app.use('/catalog', catalogRouter);
app.use('/cart', cartRouter);`,
			"catalog.ts": `import { Router } from 'express';
const router = Router();
router.get('/products', (req, res) => { const { keyword } = req.query; res.json([]); });
router.get('/products/:sku', (req, res) => { res.json({}); });
router.post('/products', (req, res) => { const { sku, name } = req.body; res.json({ sku, name }); });
router.put('/products/:sku', (req, res) => { const { name } = req.body; res.json({ name }); });
router.delete('/products/:sku', (req, res) => { res.json({}); });
export default router;`,
			"cart.ts": `import { Router } from 'express';
const router = Router();
router.get('/', (req, res) => { res.json({}); });
router.post('/items', (req, res) => { const { sku } = req.body; res.json({}); });
router.delete('/items/:sku', (req, res) => { res.json({}); });
export default router;`,
		},
		spec: `{
  "swagger": "2.0",
  "paths": {
    "/catalog/products": {
      "get": {
        "parameters": [{"name": "keyword", "in": "query", "required": false, "type": "string"}],
        "responses": {"200": {"description": "OK", "schema": {"type": "object"}}}
      },
      "post": {
        "parameters": [{"name": "body", "in": "body", "required": true, "schema": {"$ref": "#/definitions/ProductBody"}}],
        "responses": {"200": {"description": "OK", "schema": {"type": "object", "properties": {"sku": {"type": "string"}, "name": {"type": "string"}}}}}
      }
    },
    "/catalog/products/{sku}": {
      "get": {
        "parameters": [{"name": "sku", "in": "path", "required": true, "type": "string"}],
        "responses": {"200": {"description": "OK", "schema": {"type": "object"}}}
      },
      "put": {
        "parameters": [
          {"name": "sku", "in": "path", "required": true, "type": "string"},
          {"name": "body", "in": "body", "required": true, "schema": {"type": "object", "properties": {"name": {"type": "string"}}}}
        ],
        "responses": {"200": {"description": "OK", "schema": {"type": "object", "properties": {"name": {"type": "string"}}}}}
      },
      "delete": {
        "parameters": [{"name": "sku", "in": "path", "required": true, "type": "string"}],
        "responses": {"200": {"description": "OK", "schema": {"type": "object"}}}
      }
    },
    "/cart": {
      "get": {"responses": {"200": {"description": "OK", "schema": {"type": "object"}}}}
    },
    "/cart/items": {
      "post": {
        "parameters": [{"name": "body", "in": "body", "required": true, "schema": {"type": "object", "properties": {"sku": {"type": "string"}}}}],
        "responses": {"200": {"description": "OK", "schema": {"type": "object"}}}
      }
    }
  },
  "definitions": {
    "ProductBody": {
      "type": "object",
      "properties": {"sku": {"type": "integer"}, "name": {"type": "string"}}
    }
  }
}`,
		expectedRoutes: []string{
			"GET /catalog/products",
			"GET /catalog/products/{sku}",
			"POST /catalog/products",
			"PUT /catalog/products/{sku}",
			"DELETE /catalog/products/{sku}",
			"GET /cart",
			"POST /cart/items",
			"DELETE /cart/items/{sku}",
		},
		expectedDrifts: []string{
			// The route sends [] while the Swagger response declares an object.
			"GET /catalog/products:type_changed:response.200",
			"POST /catalog/products:type_changed:requestBody.sku",
			"DELETE /cart/items/{sku}:missing_in_doc:endpoint",
		},
	}
}
