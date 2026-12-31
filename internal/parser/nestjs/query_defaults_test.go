package nestjs

import "testing"

func TestQueryDefaultsAndPipeOrder(t *testing.T) {
	dir := tsProject(t, map[string]string{"items.ts": `
@Controller("items")
class Items {
 @Get()
 list(
   @Query("limit", new DefaultValuePipe(10), ParseIntPipe) limit: number,
   @Query("offset", new DefaultValuePipe(0)) offset,
   @Query("sort", new DefaultValuePipe("desc")) sort: string,
   @Query("empty", new DefaultValuePipe('')) empty: string,
   @Query("ratio", new DefaultValuePipe(-1.25)) ratio: number,
   @Query("active", new DefaultValuePipe(false), ParseBoolPipe) active,
   @Query("init") init = 2,
   @Query("dynamic", new DefaultValuePipe(compute())) dynamic: number,
   @Query("optional", new ParseIntPipe({optional:true})) optional: number,
   @Query("first", ParseIntPipe, new DefaultValuePipe(2)) first: number,
   @Query("mandatory") mandatory: string,
 ) {}
}`})
	want := map[string]any{"limit": float64(10), "offset": float64(0), "sort": "desc", "empty": "", "ratio": -1.25, "active": false, "init": float64(2), "dynamic": nil, "optional": nil, "first": nil, "mandatory": nil}
	params := tsRoutes(t, dir)["/items"].Parameters
	for _, p := range params {
		val, ok := want[p.Name]
		required := p.Name == "first" || p.Name == "mandatory"
		if !ok || p.In != "query" || p.Required != required || p.Schema == nil || p.Schema.Default != val {
			t.Fatalf("unexpected %s: %+v, schema %+v", p.Name, p, p.Schema)
		}
		if p.Name == "offset" && p.Schema.Type != "number" || p.Name == "active" && p.Schema.Type != "boolean" {
			t.Errorf("wrong type for %s: %v", p.Name, p.Schema.Type)
		}
		delete(want, p.Name)
	}
	if len(want) > 0 {
		t.Errorf("missing parameters: %v", want)
	}
}
