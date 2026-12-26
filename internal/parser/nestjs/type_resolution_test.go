package nestjs

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tangchengxiang666/DocSync/internal/adapter/openapi"
	"github.com/tangchengxiang666/DocSync/internal/diff"
	"github.com/tangchengxiang666/DocSync/internal/ir"
	"github.com/tangchengxiang666/DocSync/internal/patch"
)

func tsProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func tsRoutes(t *testing.T, dir string) map[string]ir.Endpoint {
	t.Helper()
	c, err := New().Parse(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, _, err := patch.Export(c, patch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi.LoadBytes(raw, true)
	if err != nil {
		t.Fatal(err)
	}
	if r := diff.Compare(c, spec); r.DriftedEndpoints != 0 {
		t.Fatalf("round trip: %+v", r.Endpoints)
	}
	routes := map[string]ir.Endpoint{}
	for _, ep := range spec.Endpoints {
		routes[ep.Path] = ep
	}
	return routes
}

// Edits in progress can leave unbalanced source text. Parsing a partial
// declaration must terminate and must never panic.
func FuzzTypeExpression(f *testing.F) {
	for _, typ := range []string{
		"{ name: string; age: number }[]",
		"Record<string, ReadonlyArray<{x?: number}>>",
		"({x:string} | {y:number}) & {id: string}",
		"{child?: T[]}", "T | undefined", "Partial<Pick<T, 'key'>>",
		"{ @ApiProperty({name:'x,y'}) x!:",
	} {
		f.Add(typ)
	}
	f.Fuzz(func(t *testing.T, typ string) {
		if len(typ) > 4096 {
			t.Skip()
		}
		idx := newIndex()
		routes := idx.parseFile("type T = "+typ+"; @Controller('test') class C { @Post() f(@Body() b:T):T {} }", "probe.ts")
		buildEndpoints(idx, routes)
	})
}

func TestTypeAliasesThroughReExport(t *testing.T) {
	dir := tsProject(t, map[string]string{
		"types.ts": `export type Keys='a'|'b'
export type Maybe<T>=T|undefined
export type Box<T>={ data:T }
export class Model {static instances:number; @ApiProperty({required:true}) key?:string; title:Maybe<string>}`,
		"index.ts": `export type {Box, Maybe, Keys as Status} from './types'
export {Model} from './types'`,
		"controller.ts": `import {Box, Maybe, Model, type Status} from './index'
@Controller("v") class C {
    @Post("boxes") nested(@Body() body: Box<Box<string>>):void {const x=/\{/}
    @Post("maybe") maybe(@Body() body: Maybe<Model>):void {}
    @Post("keys") keys(@Body() body: Record<Status,string>):void {}
    @Post("nullable") nullable(@Body() body: Model | null):void {}
}`,
	})
	routes := tsRoutes(t, dir)
	if len(routes) != 4 {
		t.Fatalf("routes %+v", routes)
	}
	if routes["/v/boxes"].RequestBody.Properties["data"].Properties["data"].Type != "string" {
		t.Fatal("nested generic cut off")
	}
	maybe := routes["/v/maybe"]
	fields := maybe.RequestBody.Properties
	if maybe.RequestBodyRequired == nil || *maybe.RequestBodyRequired || len(fields) != 2 || !fields["key"].Required || fields["title"].Required || fields["title"].Type != "string" {
		t.Fatalf("optional body: %+v", maybe)
	}
	keys := routes["/v/keys"].RequestBody.Properties
	if len(keys) != 2 || !keys["a"].Required || !keys["b"].Required {
		t.Fatalf("finite keys: %+v", keys)
	}
	if s := routes["/v/nullable"].RequestBody; !s.Nullable || maybe.RequestBody.Nullable {
		t.Fatal("nullable component leaked across uses")
	}
	for _, change := range []string{"index.ts", "types.ts"} {
		c, err := New().ParseChanged(dir, []string{change})
		if err != nil || len(c.Endpoints) != 4 {
			t.Fatalf("changed %s: %+v %v", change, c, err)
		}
	}
}

func TestTypeExpressionsRoundTrip(t *testing.T) {
	dir := tsProject(t, map[string]string{"api.ts": `
type AliasObj = { name: string; age: number }
type AliasArr = string[]
@Controller("api") export class Books {
    @Post("inline") a(@Body() body: {name: string; age: number}): void {}
    @Post("alias") b(@Body() body: AliasObj): void {}
    @Post("strings") c(@Body() body: AliasArr): void {}
    @Post("objects") d(@Body() body: {name: string}[]): void {}
    @Post("map") e(@Body() body: Record<string, string>): void {}
    @Post("union") f(@Body() body: {name: string} | {age: number}): void {}
    @Get("fields") g(@Query() query: AliasObj): void {}
    @Get("inlineQuery") h(@Query() query: { page: string, size?: number }): void {}
}`})
	routes := tsRoutes(t, dir)
	if len(routes) != 8 {
		t.Fatalf("routes %v", routes)
	}
	body := func(path string) *ir.Schema {
		t.Helper()
		s := routes["/api/"+path].RequestBody
		if s == nil {
			t.Fatalf("missing %s", path)
		}
		return s
	}
	for _, name := range []string{"inline", "alias"} {
		s := body(name)
		if s.Type != "object" || len(s.Properties) != 2 || s.Properties["name"].Type != "string" || s.Properties["age"].Type != "number" || !s.Properties["age"].Required {
			t.Fatalf("%s: %+v", name, s)
		}
	}
	if s := body("strings"); s.Type != "array" || s.Items.Type != "string" {
		t.Fatalf("strings %+v", s)
	}
	if s := body("objects"); s.Type != "array" || s.Items.Type != "object" || s.Items.Properties["name"].Type != "string" {
		t.Fatalf("objects %+v", s)
	}
	if s := body("map"); s.Type != "object" || s.AdditionalProperties == nil || s.AdditionalProperties.Type != "string" {
		t.Fatalf("map %+v", s)
	}
	if s := body("union"); s.Type != "object" || len(s.AnyOf) != 2 || !s.AnyOf[0].Properties["name"].Required || !s.AnyOf[1].Properties["age"].Required || s.Properties["age"].Required {
		t.Fatalf("union %+v", s)
	}
	for path, want := range map[string][]string{"fields": {"age:number!", "name:string!"}, "inlineQuery": {"page:string!", "size:number"}} {
		var got []string
		for _, p := range routes["/api/"+path].Parameters {
			if p.In != "query" {
				t.Errorf("unexpected %s", p.In)
			}
			v := p.Name + ":" + p.Schema.Type
			if p.Required {
				v += "!"
			}
			got = append(got, v)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", path, got, want)
		}
	}
}

func TestAliasesGenericsAndIncrementalScope(t *testing.T) {
	dir := tsProject(t, map[string]string{
		"a/index.ts": `export interface User {code: string; hits?: number}
export type Tree = {value: User; kids?: Tree[]}
export type ById<T> = Record<string, readonly T[]>`,
		"b.ts": `export interface User {other: boolean}
export class Box<T> { @ApiProperty() data!: T; labels: { [key:string]: User } }`,
		"api.ts": `import type { User as Person, ById, Tree } from './a'
import * as b from './b.js'
type Save<T> = Pick<T, 'code'> & { 'x-note'?: string; info: ById<T> }
@Controller('books') class Books {
  @Post("write") @HttpCode(202)
  save(@Body(new ValidationPipe({ transform:true })) body: Save<Person>, @Query('page') p = 1): Promise<b.Box<Person>> {}
  @Get("other") get(): b.Box<number> {}
  @Get("tree") tree(): Tree {}
  @Get("query") list(@Query() filter: Partial<Person>): Promise<{ found: boolean; rows: Array<Person> }> {}
  @Get("swagger") @ApiOkResponse({ type: () => [Person] }) fromSwagger(): any {}
  @Get("scalar") scalar(): number {}
}`})
	routes := tsRoutes(t, dir)
	write := routes["/books/write"]
	if len(routes) != 6 || len(write.Parameters) != 1 || write.Parameters[0].Required || write.Parameters[0].Schema.Type != "number" {
		t.Fatalf("routes %+v", routes)
	}
	fields := write.RequestBody.Properties
	if len(fields) != 3 || fields["code"].Type != "string" || fields["x-note"].Required || fields["info"].AdditionalProperties.Items.Properties["hits"].Required {
		t.Fatalf("fields %+v", fields)
	}
	box := write.Responses["202"].Properties
	if box["data"].Properties["code"].Type != "string" || box["labels"].AdditionalProperties.Properties["other"].Type != "boolean" {
		t.Fatalf("wrong scope: %+v", box)
	}
	if routes["/books/other"].Responses["200"].Properties["data"].Type != "number" {
		t.Fatal("generic instances shared a component")
	}
	if s := routes["/books/tree"].Responses["200"]; s.Properties["kids"].Items.Type != "object" {
		t.Fatal("recursive alias")
	}
	list := routes["/books/query"]
	if len(list.Parameters) != 2 || list.Parameters[0].Required || list.Responses["200"].Properties["rows"].Items.Properties["code"].Type != "string" {
		t.Fatalf("list: %+v", list)
	}
	if routes["/books/swagger"].Responses["200"].Items.Properties["code"] == nil || routes["/books/scalar"].Responses["200"].Type != "number" {
		t.Fatal("decorator crossed method boundary")
	}
	for _, file := range []string{"a/index.ts", filepath.Join(dir, "a", "index.ts")} {
		c, err := New().ParseChanged(dir, []string{file})
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, ep := range c.Endpoints {
			paths = append(paths, ep.Path)
		}
		if !reflect.DeepEqual(paths, []string{"/books/query", "/books/swagger", "/books/tree", "/books/write"}) {
			t.Fatalf("%s: %v", file, paths)
		}
	}
}
