package aspnet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestParseAspNetRoutes(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, dir, "OrdersController.cs", `
using Microsoft.AspNetCore.Mvc;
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
}
`)
	mustWrite(t, dir, "Dtos.cs", `
using System.ComponentModel.DataAnnotations;
public class OrderDto { public int Id { get; set; } public string Name { get; set; } }
public class CreateOrderDto {
    [Required] public string Sku { get; set; }
    public int? Qty { get; set; }
}
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"GET /api/Orders", "GET /api/Orders/{id}", "POST /api/Orders"}
	got := map[string]bool{}
	for _, ep := range c.Endpoints {
		got[epKey(ep)] = true
	}
	for _, w := range want {
		if !got[w] {
			t.Fatalf("missing %s got %v", w, got)
		}
	}
	var list *ir.Schema
	for _, ep := range c.Endpoints {
		if epKey(ep) == "GET /api/Orders" {
			list = ep.Responses["200"]
			break
		}
	}
	if list == nil || list.Type != "array" {
		t.Fatalf("List response should be array, got %+v", list)
	}
}

func TestParseChangedFiltersByDirtyFile(t *testing.T) {
	dir := t.TempDir()
	ctrl := filepath.Join(dir, "OrdersController.cs")
	other := filepath.Join(dir, "OtherController.cs")
	mustWrite(t, dir, "OrdersController.cs", `
[ApiController]
[Route("api/[controller]")]
public class OrdersController : ControllerBase {
    [HttpGet]
    public ActionResult<List<OrderDto>> List() => null;
}
`)
	mustWrite(t, dir, "OtherController.cs", `
[ApiController]
[Route("api/[controller]")]
public class OtherController : ControllerBase {
    [HttpGet("ping")]
    public string Ping() => "ok";
}
`)
	c, err := New().ParseChanged(dir, []string{ctrl})
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range c.Endpoints {
		if strings.Contains(ep.Path, "ping") || strings.Contains(strings.ToLower(ep.Path), "other") {
			t.Fatalf("unexpected endpoint from other file: %+v", ep)
		}
	}
	if len(c.Endpoints) == 0 {
		t.Fatal("expected Orders endpoint")
	}
	_ = other
}

func TestAspNetLongPathParamsAndJsonPropertyName(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, dir, "BookDto.cs", `
using System.Text.Json.Serialization;
public class BookDto {
    [JsonPropertyName("page_count")]
    public int Pages { get; set; }
    [JsonPropertyName("book_title")] public string Title { get; set; }
}
`)
	mustWrite(t, dir, "BooksController.cs", `
[ApiController]
[Route("api/books")]
public class BooksController : ControllerBase {
    [HttpGet("{id:long}")]
    public ActionResult<BookDto> GetByConstraint(long id) => null;

    [HttpGet("by-id/{id}")]
    public ActionResult<BookDto> GetBySig(long id) => null;
}
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 2 {
		t.Fatalf("expected 2 endpoints, got %+v", c.Endpoints)
	}
	for _, ep := range c.Endpoints {
		if len(ep.Parameters) != 1 || ep.Parameters[0].Schema == nil || ep.Parameters[0].Schema.Type != "integer" {
			t.Fatalf("expected integer path param id for %s %s, got %+v", ep.Method, ep.Path, ep.Parameters)
		}
		resp := ep.Responses["200"]
		if resp == nil || resp.Properties["page_count"] == nil || resp.Properties["book_title"] == nil {
			t.Fatalf("expected JsonPropertyName fields page_count & book_title, got %+v", resp)
		}
		if resp.Properties["Pages"] != nil {
			t.Fatalf("unexpected original C# property name Pages when JsonPropertyName is set")
		}
	}
}

func TestAspNetPositionalRecordParams(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, dir, "ProductsController.cs", `
public record CreateProductDto(string Name, decimal Price, string? Description);

[ApiController]
[Route("api/products")]
public class ProductsController : ControllerBase {
    [HttpPost]
    public ActionResult<CreateProductDto> Create([FromBody] CreateProductDto req) => null;
}
`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].RequestBody == nil {
		t.Fatalf("unexpected endpoints: %+v", c.Endpoints)
	}
	props := c.Endpoints[0].RequestBody.Properties
	if props["Name"] == nil || props["Name"].Type != "string" || !props["Name"].Required {
		t.Fatalf("expected required string Name, got %+v", props["Name"])
	}
	if props["Price"] == nil || props["Price"].Type != "number" || !props["Price"].Required {
		t.Fatalf("expected required number Price, got %+v", props["Price"])
	}
	if props["Description"] == nil || props["Description"].Type != "string" || props["Description"].Required || !props["Description"].Nullable {
		t.Fatalf("expected optional nullable string Description, got %+v", props["Description"])
	}
}

func mustWrite(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

func epKey(ep ir.Endpoint) string {
	return strings.ToUpper(ep.Method) + " " + ir.NormalizeHTTPPath(ep.Path)
}

func TestComplexQueryBinding(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, dir, "Query.cs", `public sealed class SearchQuery {
    [FromQuery(Name="q")]
    public string? Term { get; set; }
    [Required] public int Page { get; init; }
    private int Secret { get; set; }
    public string ReadOnly { get; }
    [BindNever] public int Ignored { get; set; }
    public string PrivateSet { get; private set; }
}
public record Filter(string Text, int? Limit);`)
	mustWrite(t, dir, "SearchController.cs", `[ApiController]
[Route("api/search")]
public class SearchController : ControllerBase {
    [HttpGet("query")]
    public IActionResult Search([FromQuery] SearchQuery query) => Ok();
    [HttpGet("record")]
    public IActionResult Record([FromQuery(Name="filter")] Filter query) => Ok();
    [HttpGet("bare")]
    public IActionResult Bare(Filter query) => Ok();
    [HttpGet("properties")]
    public IActionResult Properties(
        SearchQuery query,
        [FromServices] Filter service) => Ok();
    [HttpGet("simple")]
    public IActionResult Simple([FromQuery] string q, [FromQuery] int page) => Ok();
}`)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 5 {
		t.Fatal(c.Endpoints)
	}
	for _, ep := range c.Endpoints {
		got := map[string]string{}
		for _, p := range ep.Parameters {
			got[p.Name] = p.Schema.Type
			if p.In != "query" || (p.Name == "Page" && !p.Required) {
				t.Errorf("incorrect param %+v", p)
			}
		}
		switch ep.MethodName {
		case "Search", "Properties":
			if len(got) != 2 || got["q"] != "string" || got["Page"] != "integer" {
				t.Errorf("query %v", got)
			}
		case "Record":
			if len(got) != 2 || got["filter.Text"] != "string" || got["filter.Limit"] != "integer" {
				t.Errorf("record %v", got)
			}
		case "Bare":
			if len(got) != 0 || ep.RequestBody == nil || ep.RequestBody.Properties["Text"] == nil {
				t.Errorf("unexpected implicit binding %+v", ep)
			}
		case "Simple":
			if len(got) != 2 || got["q"] != "string" || got["page"] != "integer" {
				t.Errorf("simple %v", got)
			}
		default:
			t.Errorf("unknown action %s", ep.MethodName)
		}
	}
}
