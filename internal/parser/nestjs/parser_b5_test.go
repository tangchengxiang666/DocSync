package nestjs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseTSFieldsSkipsMethodsAndComments(t *testing.T) {
	dir := t.TempDir()
	src := `
export class PageDto {
  // format: YYYY-MM-DD
  createdAt: string;
  constructor(x: number) {}
  save(): void {}
  page: number;
}
@Controller('pages')
export class P {
  @Get()
  list(): PageDto { return null as any; }
}
`
	_ = os.WriteFile(filepath.Join(dir, "p.ts"), []byte(src), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	sch := c.Endpoints[0].Responses["200"]
	if sch.Properties["save"] != nil || sch.Properties["constructor"] != nil {
		t.Fatalf("fields=%+v", sch.Properties)
	}
	if sch.Properties["page"] == nil {
		t.Fatal("missing page field")
	}
}

func TestCommentedRouteIgnored(t *testing.T) {
	dir := t.TempDir()
	src := `
@Controller('pets')
export class P {
  // @Get('old')
  @Get('live')
  live(): string { return 'ok'; }
}
`
	_ = os.WriteFile(filepath.Join(dir, "p.ts"), []byte(src), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 || c.Endpoints[0].Path != "/pets/live" {
		t.Fatalf("eps=%+v", c.Endpoints)
	}
}

func TestNestedPromiseResultResponse(t *testing.T) {
	dir := t.TempDir()
	src := `
export class UserVo { id: number; }
@Controller('users')
export class U {
  @Get('x')
  get(@Param("id") id: string): Promise<Result<UserVo>> { return null as any; }
}
interface Result<T> {}
`
	_ = os.WriteFile(filepath.Join(dir, "u.ts"), []byte(src), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Endpoints) != 1 {
		t.Fatalf("n=%d", len(c.Endpoints))
	}
	if c.Endpoints[0].Responses["200"] == nil || c.Endpoints[0].Responses["200"].Properties["id"] == nil {
		t.Fatalf("resp=%+v", c.Endpoints[0].Responses["200"])
	}
}

func TestTenantControllerAndQueryTypes(t *testing.T) {
	dir := t.TempDir()
	src := `
@Controller(':tenant/users')
export class Users {
  @Get()
  list(
    @Query('q') q: string,
    @Query('n') n: number,
  ): Promise<string> {
    return null as any;
  }
}
`
	_ = os.WriteFile(filepath.Join(dir, "u.ts"), []byte(src), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	ep := c.Endpoints[0]
	if ep.Path != "/{tenant}/users" {
		t.Fatalf("path=%s", ep.Path)
	}
	for _, p := range ep.Parameters {
		if p.Name == "q" && p.Schema != nil && p.Schema.Type != "string" {
			t.Fatalf("q type=%s", p.Schema.Type)
		}
	}
}

func TestApiPropertyOptionalNoSemicolon(t *testing.T) {
	dir := t.TempDir()
	src := `
export class D {
  @ApiProperty({ required: false })
  note: string
}
@Controller('d')
export class C {
  @Post()
  post(@Body() d: D): D { return d; }
}
`
	_ = os.WriteFile(filepath.Join(dir, "d.ts"), []byte(src), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	sch := c.Endpoints[0].RequestBody
	if sch == nil || sch.Properties["note"] == nil || sch.Properties["note"].Required {
		t.Fatalf("note=%+v", sch)
	}
}

func TestInterfaceOptionalFieldRequired(t *testing.T) {
	dir := t.TempDir()
	src := `
export interface UserDto {
  id: number;
  nickname?: string;
}
@Controller('u')
export class U {
  @Get()
  f(): UserDto { return null as any; }
}
`
	_ = os.WriteFile(filepath.Join(dir, "u.ts"), []byte(src), 0644)
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	sch := c.Endpoints[0].Responses["200"]
	id, nick := sch.Properties["id"], sch.Properties["nickname"]
	if id == nil || !id.Required {
		t.Fatalf("id=%+v", id)
	}
	if nick == nil || nick.Required {
		t.Fatalf("nickname=%+v", nick)
	}
}

func TestParseChangedArrayPromise(t *testing.T) {
	dir := t.TempDir()
	dto := `export class UserVo { id: number; }`
	ctrl := `
import { Controller, Get } from '@nestjs/common';
import { UserVo } from './vo';
@Controller('x')
export class C {
  @Get()
  all(): Promise<UserVo[]> { return null as any; }
}
`
	_ = os.WriteFile(filepath.Join(dir, "vo.ts"), []byte(dto), 0644)
	_ = os.WriteFile(filepath.Join(dir, "c.ts"), []byte(ctrl), 0644)
	out, err := New().ParseChanged(dir, []string{filepath.Join(dir, "vo.ts")})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Endpoints) == 0 {
		t.Fatal("expected route when UserVo changes")
	}
}