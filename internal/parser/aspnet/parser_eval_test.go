package aspnet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestEvalSuitePutBody(t *testing.T) {
	dir := t.TempDir()
	controller := `using Microsoft.AspNetCore.Mvc;
[ApiController]
[Route("api/[controller]")]
public class OrdersController : ControllerBase
{
    [HttpPut("{id:int}")]
    public ActionResult<OrderDto> Update(int id, [FromBody] CreateOrderDto req) { return null; }
}`
	dtos := `using System.ComponentModel.DataAnnotations;
public class OrderDto { public int Id { get; set; } public string Sku { get; set; } public int Qty { get; set; } }
public class CreateOrderDto {
    [Required] public string Sku { get; set; }
    public int? Qty { get; set; }
}`
	if err := os.WriteFile(filepath.Join(dir, "OrdersController.cs"), []byte(controller), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Dtos.cs"), []byte(dtos), 0644); err != nil {
		t.Fatal(err)
	}
	models := map[string]*ir.Schema{}
	parseModels(dtos, models)
	if models["CreateOrderDto"] == nil || len(models["CreateOrderDto"].Properties) == 0 {
		t.Fatalf("CreateOrderDto=%+v", models["CreateOrderDto"])
	}
	for i, line := range strings.Split(controller, "\n") {
		if strings.Contains(line, "HttpPut") {
			t.Log("sig=", joinMethodSignature(strings.Split(controller, "\n"), i))
			t.Log("body=", reFromBody.FindStringSubmatch(joinMethodSignature(strings.Split(controller, "\n"), i)))
		}
	}
	routes := parseControllerFile(filepath.Join(dir, "OrdersController.cs"), controller, models)
	if len(routes) != 1 || routes[0].RequestBody == nil {
		t.Fatalf("direct routes=%+v", routes)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range c.Endpoints {
		if ep.Method == "PUT" {
			if ep.RequestBody == nil || len(ep.RequestBody.Properties) == 0 {
				t.Fatalf("PUT body=%+v", ep.RequestBody)
			}
			return
		}
	}
	t.Fatal("PUT not found")
}

func TestEvalSuiteResponses(t *testing.T) {
	dir := t.TempDir()
	controller := `using Microsoft.AspNetCore.Mvc;
[ApiController]
[Route("api/[controller]")]
public class OrdersController : ControllerBase
{
    [HttpPost]
    public ActionResult<OrderDto> Create([FromBody] CreateOrderDto req) { return null; }
}`
	dtos := `using System.ComponentModel.DataAnnotations;
public class OrderDto { public int Id { get; set; } public string Sku { get; set; } public int Qty { get; set; } }
public class CreateOrderDto {
    [Required] public string Sku { get; set; }
    public int? Qty { get; set; }
}`
	_ = os.WriteFile(filepath.Join(dir, "OrdersController.cs"), []byte(controller), 0644)
	_ = os.WriteFile(filepath.Join(dir, "Dtos.cs"), []byte(dtos), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range c.Endpoints {
		if ep.Method == "POST" {
			r := ep.Responses["200"]
			if r == nil || len(r.Properties) < 3 {
				t.Fatalf("POST response=%+v", r)
			}
			return
		}
	}
	t.Fatal("no POST")
}