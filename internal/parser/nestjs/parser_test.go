package nestjs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestControllerQueryDto(t *testing.T) {
	dir := t.TempDir()
	src := `
export class PageQueryDto {
  @IsOptional()
  page?: number;
}
export class UserVo {
  @ApiProperty({ required: true })
  id: number;
}
@Controller('users')
export class UsersController {
  @Get(':id')
  @ApiOkResponse({ type: UserVo })
  find(@Param('id') id: string, @Query() q: PageQueryDto): Promise<UserVo> {
    return null;
  }
}
`
	if err := os.WriteFile(filepath.Join(dir, "users.controller.ts"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("n=%d", len(c.Endpoints))
	}
	ep := c.Endpoints[0]
	if ep.Path != "/users/{id}" {
		t.Fatalf("path=%s", ep.Path)
	}
	var hasPage bool
	for _, p := range ep.Parameters {
		if p.In == "query" && p.Name == "page" {
			hasPage = true
		}
	}
	if !hasPage {
		t.Fatalf("params=%+v", ep.Parameters)
	}
}

func TestParseChangedTS(t *testing.T) {
	dir := t.TempDir()
	dto := `export class Dto { id: number; }`
	ctrl := `
import { Controller, Post, Body } from '@nestjs/common';
import { Dto } from './dto';
@Controller('x')
export class C {
  @Post()
  create(@Body() d: Dto) {}
}
`
	_ = os.WriteFile(filepath.Join(dir, "dto.ts"), []byte(dto), 0644)
	_ = os.WriteFile(filepath.Join(dir, "c.ts"), []byte(ctrl), 0644)
	out, err := New().ParseChanged(dir, []string{filepath.Join(dir, "dto.ts")})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Endpoints) == 0 {
		t.Fatal("expected endpoints")
	}
}

func TestControllerObjectAndArrayPaths(t *testing.T) {
	dir := t.TempDir()
	src := `
import { Controller, Get, Post } from '@nestjs/common';

@Controller({ path: 'items', version: '1' })
export class ItemsController {
  @Get()
  list() {}
}

@Controller(['goods', 'products'])
export class GoodsController {
  @Post('create')
  create() {}
}

@Controller({
  path: ['v2/orders', 'v2/sales'],
  version: '2',
})
export class OrdersController {
  @Get(':id')
  detail() {}
}
`
	if err := os.WriteFile(filepath.Join(dir, "multi.controller.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, ep := range c.Endpoints {
		got[ep.Method+" "+ep.Path] = true
	}
	want := []string{
		"GET /items",
		"POST /goods/create",
		"POST /products/create",
		"GET /v2/orders/{id}",
		"GET /v2/sales/{id}",
	}
	for _, w := range want {
		if !got[w] {
			t.Fatalf("missing %s in %v", w, got)
		}
	}
}

func TestPathParamsWithoutDecorators(t *testing.T) {
	dir := t.TempDir()
	src := `@Controller('cats')
export class CatsController {
  @Get(':id')
  findOne() { return {}; }
}
@Controller({path: ':tenant/cats', version: '2'})
export class TenantController {
  @Get(':id')
  get(@Param('id') id: string, @Query('tenant') tenant: string) {}
}
`
	if err := os.WriteFile(filepath.Join(dir, "cats.ts"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 2 {
		t.Fatalf("got %+v", c.Endpoints)
	}
	for _, ep := range c.Endpoints {
		want := map[string]bool{"id": true}
		if ep.Path == "/{tenant}/cats/{id}" {
			want["tenant"] = true
		}
		for _, p := range ep.Parameters {
			if p.In != "path" {
				continue
			}
			if !want[p.Name] || !p.Required || p.Schema.Type != "string" {
				t.Fatalf("unexpected path param %+v", p)
			}
			delete(want, p.Name)
		}
		if len(want) > 0 {
			t.Errorf("%s missing params %v", ep.Path, want)
		}
	}
}

func TestComplexRouteTemplates(t *testing.T) {
	dir := t.TempDir()
	src := `@Controller({path: 'files'})
export class Files {
  @Get(':id?')
  maybe() {}
  @Get('num/:id(\\d+)')
  num() {}
  @Get('docs/{*path}')
  docs() {}
  @Get('static/*rest')
  assets() {}
  @Get('teams/:team([a-z]+)-:id(\\d{2})')
  team() {}
}`
	if err := os.WriteFile(filepath.Join(dir, "files.ts"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"/files": nil, "/files/{id}": {"id"}, "/files/num/{id}": {"id"}, "/files/docs/{path}": {"path"}, "/files/static/{rest}": {"rest"}, "/files/teams/{team}-{id}": {"team", "id"}}
	for _, ep := range c.Endpoints {
		params, ok := want[ep.Path]
		if !ok || len(ep.Parameters) != len(params) {
			t.Errorf("bad route %+v", ep)
			continue
		}
		for i, p := range ep.Parameters {
			if p.Name != params[i] || !p.Required || p.In != "path" {
				t.Errorf("invalid parameter %+v", p)
			}
		}
		if ep.Path == "/files/num/{id}" && ep.Parameters[0].Schema.Pattern != `\d+` {
			t.Errorf("lost constraint: %+v", ep.Parameters[0].Schema)
		}
		delete(want, ep.Path)
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
}

func TestExplicitRouteWinsOverOptionalVariant(t *testing.T) {
	src := `@Controller('teams/:team(\\d+)')
export class Files {
    @Get(':file?')
    getFile() {}
    @Get()
    list() {}
}`
	eps := buildEndpoints(nil, parseController(src, "files.ts"))
	if len(eps) != 2 || eps[0].MethodName != "list" || eps[1].MethodName != "getFile" {
		t.Fatalf("unexpected handlers: %+v", eps)
	}
	for _, ep := range eps {
		if len(ep.Parameters) == 0 || ep.Parameters[0].Name != "team" || ep.Parameters[0].Schema.Pattern != `\d+` {
			t.Fatalf("missing controller constraint: %+v", ep)
		}
	}
}

func TestDefiniteAssignmentDTO(t *testing.T) {
	dir := t.TempDir()
	src := `export class CreateCatDto {
    @ApiProperty()
    name!: string;
    @IsOptional()
    public readonly nickname!: string;
    age?: number;
    title!: string;
}
@Controller('cats')
export class CatsController {
    @Post()
    create(@Body() dto: CreateCatDto) {}
}`
	if err := os.WriteFile(filepath.Join(dir, "cats.ts"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	c, err := New().Parse(dir)
	if err != nil || len(c.Endpoints) != 1 || c.Endpoints[0].RequestBody == nil {
		t.Fatalf("no body %+v %v", c, err)
	}
	props := c.Endpoints[0].RequestBody.Properties
	for name, required := range map[string]bool{"name": true, "title": true, "nickname": false, "age": false} {
		if props[name] == nil || props[name].Required != required {
			t.Errorf("wrong field %s: %+v", name, props[name])
		}
	}
}

func TestMappedDTOsAndFieldBodies(t *testing.T) {
	dir := t.TempDir()
	for f, src := range map[string]string{"base.ts": `export class BaseDto {
 title!: string; page!: number; tag?: string;
}`, "app.ts": `class Part extends PartialType(BaseDto) {}
export class Pick extends PickType(BaseDto, ['title', 'tag'] as const) {}
export class Omit extends OmitType(BaseDto, ["page"] as const) {}
export class Nested extends PartialType(PickType(BaseDto, ['title'] as const)) {
 extra!: string;
}
@Controller('books')
export class BooksController {
 @Post('part')
 part(@Body() input: Part) {}
 @Post('pick')
 pick(@Body() input: Pick) {}
 @Post('omit')
 omit(@Body() input: Omit) {}
 @Post('nested')
 nested(@Body() input: Nested) {}
 @Post('single')
 single(@Body('title') value: string) {}
 @Post('fields')
 fields(@Body('title') value: string, @Body("payload") data: BaseDto) {}
 @Get()
 search(@Query() q: BaseDto) {}
}`} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, inc := range []bool{false, true} {
		c, err := New().Parse(dir)
		if inc {
			c, err = New().ParseChanged(dir, []string{filepath.Join(dir, "base.ts")})
		}
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]int{"/books": 3, "/books/part": 3, "/books/pick": 2, "/books/omit": 2, "/books/nested": 2, "/books/fields": 2}
		if !inc {
			want["/books/single"] = 1
		}
		for _, ep := range c.Endpoints {
			n := want[ep.Path]
			delete(want, ep.Path)
			if ep.Path == "/books" {
				ps := ep.Parameters
				if len(ps) != 3 || ps[0].Name != "page" || ps[1].Name != "tag" || ps[2].Name != "title" || !ps[2].Required {
					t.Errorf("query %+v", ps)
				}
				continue
			}
			if ep.RequestBody == nil || ep.RequestBody.Type != "object" || len(ep.RequestBody.Properties) != n {
				t.Errorf("wrong body %s %+v", ep.Path, ep.RequestBody)
				continue
			}
			p := ep.RequestBody.Properties
			if p["title"] == nil || p["title"].Type != "string" {
				t.Errorf("title %s %v", ep.Path, p)
				continue
			}
			switch ep.Path {
			case "/books/part":
				if p["title"].Required || p["page"].Required {
					t.Error("partial")
				}
			case "/books/nested":
				if p["title"].Required || p["extra"] == nil || !p["extra"].Required {
					t.Error("nested")
				}
			case "/books/pick", "/books/omit":
				if !p["title"].Required || p["tag"] == nil || p["tag"].Required || p["page"] != nil {
					t.Error("selection")
				}
			case "/books/fields":
				if p["payload"] == nil || p["payload"].Properties["page"] == nil {
					t.Error("named object")
				}
			}
		}
		if len(want) > 0 {
			t.Errorf("incremental=%v missing %v", inc, want)
		}
	}
}

func TestIntersectionDTO(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"extra.ts": `export class ExtraDto {
   tags!: string[];
   isbn: string;
 }`,
		"books.controller.ts": `export class BookDto {
   title!: string;
   pages: number;
 }
 export class Combined extends IntersectionType(BookDto, PartialType(ExtraDto)) {}
 @Controller('books')
 export class BooksController {
   @Post()
   save(@Body() data: Combined) {}
 }`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := New().ParseChanged(dir, []string{filepath.Join(dir, "extra.ts")})
	if err != nil || len(c.Endpoints) != 1 || c.Endpoints[0].RequestBody == nil {
		t.Fatalf("%v %+v", err, c)
	}
	fields := c.Endpoints[0].RequestBody.Properties
	if len(fields) != 4 || fields["title"] == nil || !fields["title"].Required || fields["tags"] == nil || fields["tags"].Type != "array" || fields["tags"].Required || fields["isbn"].Required {
		t.Fatalf("fields: %+v", fields)
	}
}
