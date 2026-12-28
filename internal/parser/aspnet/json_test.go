package aspnet

import (
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/ir"
)

func TestMVCJSONNaming(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, dir, "Program.cs", `
// services.AddControllers().AddJsonOptions(o => o.JsonSerializerOptions.PropertyNamingPolicy = null);
var example = "o.JsonSerializerOptions.PropertyNamingPolicy = null;";
var local = new JsonSerializerOptions { PropertyNamingPolicy = null };`)
	mustWrite(t, dir, "Items.cs", `
public record CreateItem(string Name, int? Age, List<string> Tags, Dictionary<string, int> Meta,
 [property: JsonPropertyName("Exact_Key")] string Code, List<Child> RelatedItems);
public class Child {
 public string URLValue { get; set; } [JsonPropertyName("display_Name")] public string DisplayName { get; set; }
 public int HTTPStatus { get; set; }
 public Child Next { get; set; }
}
[ApiController]
[Route("items")]
public class ItemsController : ControllerBase {
 [HttpPost] public ActionResult<CreateItem> Create(CreateItem item) => Ok(item);
 [HttpGet] public IActionResult Search([FromQuery] Child query) => Ok();
 [HttpPost("form")] public IActionResult Form([FromForm] Child value) => Ok();
}`)
	c, err := New().Parse(dir)
	if err != nil || len(c.Endpoints) != 3 {
		t.Fatalf("scan: %+v %v", c, err)
	}
	for _, ep := range c.Endpoints {
		switch {
		case ep.Path == "/items/form":
			if ep.RequestBody == nil || ep.RequestBody.Properties["DisplayName"] == nil || ep.RequestBody.Properties["URLValue"] == nil {
				t.Fatalf("form binding: %+v", ep)
			}
		case ep.Method == "GET":
			if len(ep.Parameters) != 4 || ep.Parameters[0].Name != "URLValue" || ep.Parameters[1].Name != "DisplayName" {
				t.Fatalf("query binding: %+v", ep.Parameters)
			}
		default:
			for _, s := range []*ir.Schema{ep.RequestBody, ep.Responses["200"]} {
				if s == nil || len(s.Properties) != 6 {
					t.Fatalf("JSON schema: %+v", s)
				}
				p := s.Properties
				if p["name"] == nil || !p["name"].Required || p["age"] == nil || !p["age"].Nullable || p["Exact_Key"] == nil ||
					p["tags"].Items.Type != "string" || p["meta"].AdditionalProperties.Type != "integer" {
					t.Fatalf("record: %+v", p)
				}
				child := p["relatedItems"].Items.Properties
				if len(child) != 4 || child["urlValue"] == nil || child["httpStatus"] == nil || child["display_Name"] == nil || len(child["next"].Properties) != 0 {
					t.Fatalf("nested model: %+v", child)
				}
			}
		}
	}
}

func TestMVCNamingPolicy(t *testing.T) {
	for policy, want := range map[string]string{"null": "ItemName", "JsonNamingPolicy.CamelCase": "itemName"} {
		dir := t.TempDir()
		mustWrite(t, dir, "Program.cs", `services.AddControllers().AddJsonOptions(o => { o.JsonSerializerOptions.PropertyNamingPolicy = `+policy+`; });`)
		mustWrite(t, dir, "Model.cs", `public class Item { public string ItemName {get;set;} [JsonPropertyName("SKU")] public string Code {get;set;} }
[ApiController]
public class ItemsController : ControllerBase {
 [HttpPost("items")] public ActionResult<Item> Save([FromBody] Item item) => Ok(item);
}`)
		c, err := New().ParseChanged(dir, []string{"Program.cs"})
		if err != nil || len(c.Endpoints) != 1 {
			t.Fatalf("configuration change: %+v %v", c, err)
		}
		p := c.Endpoints[0].RequestBody.Properties
		if len(p) != 2 || p[want] == nil || p["SKU"] == nil {
			t.Fatalf("policy %s: %+v", policy, p)
		}
	}
}
