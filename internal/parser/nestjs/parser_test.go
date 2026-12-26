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
