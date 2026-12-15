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