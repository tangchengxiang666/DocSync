package nestjs

import (
	"maps"
	"slices"
	"testing"
)

func TestGlobalPrefixAndURIVersioning(t *testing.T) {
	const controller = `@Controller('cats')
class Cats {
 @Get() cats():string {}
 @Get(':id') cat():string {}
}
@Controller({path:'dogs', version:'2'})
class Dogs {
 @Get() dogs():string {}
 @Version(['3','4']) @Get('new') newDogs():string {}
 @Get('health') @Version(VERSION_NEUTRAL) ping():string {}
}`
	for _, tc := range []struct {
		name, setup string
		want        []string
	}{
		{"no bootstrap", `// app.setGlobalPrefix('missing');
const text="app.enableVersioning()"; mock.setGlobalPrefix('no');`,
			[]string{"/cats", "/cats/{id}", "/dogs", "/dogs/new", "/dogs/health"}},
		{"prefix", `app.setGlobalPrefix('api');`,
			[]string{"/api/cats", "/api/cats/{id}", "/api/dogs", "/api/dogs/new", "/api/dogs/health"}},
		{"dynamic", `app.setGlobalPrefix('api/'
 + process.env.STAGE);`,
			[]string{"/cats", "/cats/{id}", "/dogs", "/dogs/new", "/dogs/health"}},
		{"uri", `app.enableVersioning({type:VersioningType.URI});`,
			[]string{"/cats", "/cats/{id}", "/v2/dogs", "/v3/dogs/new", "/v4/dogs/new", "/dogs/health"}},
		{"implicit URI", `app.enableVersioning();`,
			[]string{"/cats", "/cats/{id}", "/v2/dogs", "/v3/dogs/new", "/v4/dogs/new", "/dogs/health"}},
		{"combined", `const prefix='/api/'; const mode=VersioningType.URI;
app.setGlobalPrefix(prefix,{exclude:['dogs/health',{path:'cats',method:RequestMethod.GET}]});
app.enableVersioning({type:mode,prefix:'r',defaultVersion:'1'});`,
			[]string{"/r1/cats", "/api/r1/cats/{id}", "/api/r2/dogs", "/api/r3/dogs/new", "/api/r4/dogs/new", "/dogs/health"}},
		{"no v", `app.enableVersioning({type:VersioningType.URI, prefix:false});`,
			[]string{"/cats", "/cats/{id}", "/2/dogs", "/3/dogs/new", "/4/dogs/new", "/dogs/health"}},
		{"header", `app.setGlobalPrefix('api'); app.enableVersioning({type:VersioningType.HEADER, header:'X-Version'});`,
			[]string{"/api/cats", "/api/cats/{id}", "/api/dogs", "/api/dogs/new", "/api/dogs/health"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := tsProject(t, map[string]string{
				"main.ts":            `async function bootstrap(){ const app=await NestFactory.create(AppModule); ` + tc.setup + "\n}",
				"cats/controller.ts": controller,
				"main.spec.ts":       `app.setGlobalPrefix('test');`,
			})
			got := slices.Sorted(maps.Keys(tsRoutes(t, dir)))
			slices.Sort(tc.want)
			if !slices.Equal(tc.want, got) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAppScopeAndConfigChanges(t *testing.T) {
	dir := tsProject(t, map[string]string{
		"shop/main.ts": `const server=await NestFactory.create(App);server.setGlobalPrefix('shop');server.enableVersioning();`,
		"shop/users/controller.ts": `@Controller({path:['users','staff'], version:['1',VERSION_NEUTRAL]})
class Users { @Get() list(): string {} }`,
		"admin/bootstrap.ts":  `app.setGlobalPrefix('admin');`,
		"admin/controller.ts": `@Controller({path:'users',version:'2'}) class Admin { @Get() list():string {} }`,
		"misc.ts":             `const unrelated=true;`,
	})
	for file, want := range map[string][]string{
		"shop/main.ts":       {"/shop/staff", "/shop/users", "/shop/v1/staff", "/shop/v1/users"},
		"admin/bootstrap.ts": {"/admin/users"},
		"misc.ts":            {},
	} {
		c, err := New().ParseChanged(dir, []string{file})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, ep := range c.Endpoints {
			got = append(got, ep.Path)
		}
		if !slices.Equal(got, want) {
			t.Errorf("changed %s: got %v want %v", file, got, want)
		}
	}
}
