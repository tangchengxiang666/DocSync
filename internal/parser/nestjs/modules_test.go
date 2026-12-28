package nestjs

import (
	"maps"
	"slices"
	"testing"
)

func TestRouterModulePaths(t *testing.T) {
	const controllers = `@Controller() class Users {
		@Get() list():string {}
		@Get(':id') detail():string {}
	}
	@Controller('items') class Items { @Get() list():string {} }
	@Controller('health') class Health { @Get() ping():string {} }
	@Module({controllers:[Users]}) class UsersModule {}
	@Module({imports:[HealthModule],controllers:[Items]}) class ShopModule {}
	@Module({controllers:[Health]}) class HealthModule {}
	`
	for _, tt := range []struct {
		name, registration string
		want               []string
	}{
		{"direct", `RouterModule.register([{path:'users',module:UsersModule},{path:'shop',module:ShopModule}])`,
			[]string{"/users", "/users/{id}", "/shop/items", "/health"}},
		{"children", `RouterModule.register([{path:'svc',children:[{path:'users',module:UsersModule}, ShopModule]}])`,
			[]string{"/svc/users", "/svc/users/{id}", "/svc/items", "/health"}},
		{"last registration", `RouterModule.register([{path:'a',module:UsersModule},{path:'b',module:UsersModule}])`,
			[]string{"/b", "/b/{id}", "/items", "/health"}},
		{"dynamic", `RouterModule.register([{path:'debug' + suffix,module:UsersModule}])`,
			[]string{"/", "/{id}", "/items", "/health"}},
		{"ignore unrelated", `Another.register([{path:'a',module:UsersModule}]) /* RouterModule.register([{path:'b',module:UsersModule}]) */`,
			[]string{"/", "/{id}", "/items", "/health"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := tsProject(t, map[string]string{"app.module.ts": controllers + "@Module({imports:[UsersModule,ShopModule," + tt.registration + "]}) class AppModule {}"})
			got := slices.Sorted(maps.Keys(tsRoutes(t, dir)))
			slices.Sort(tt.want)
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSharedControllerInTwoModules(t *testing.T) {
	dir := tsProject(t, map[string]string{"main.ts": `
		@Controller() class Users { @Get() list():string {} @Get(':id') detail():string {} }
		@Module({controllers:[Users]}) class UsersModule {}
		@Module({controllers:[Users]}) class StaffModule {}
		@Module({imports:[UsersModule,StaffModule,RouterModule.register([
			{path:'people',module:UsersModule},{path:'team',module:StaffModule}
		])]}) class AppModule {}`})
	got := slices.Sorted(maps.Keys(tsRoutes(t, dir)))
	want := []string{"/people", "/people/{id}", "/team", "/team/{id}"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestModulePrefixAcrossFilesAndVersions(t *testing.T) {
	dir := tsProject(t, map[string]string{
		"main.ts": `const app = await NestFactory.create(AppModule);
		app.setGlobalPrefix('api',{exclude:['shop/items']});
		app.enableVersioning({type:VersioningType.URI,defaultVersion:'1'});`,
		"app.module.ts": `import {RouterModule as Router} from '@nestjs/core';
		import {routes as table} from './routes';
		@Module({imports:[Router.register(table)]}) export class AppModule {}`,
		"routes.ts": `import {Shop as S} from './shop';
		export const routes: Routes = [{path:'shop',module:S}];`,
		"shop.ts": `import {Items as ItemController} from './items';
		@Module({controllers:[ItemController]}) export class Shop {}`,
		"items.ts": `@Controller('items') export class Items {
			@Get() list():string {}
			@Get(':id') @Version(['2','3']) item():string {}
		}`,
		"misc.ts": `@Controller('misc') class Items { @Get() ping():string {} }`,
	})
	mounted := []string{"/api/v2/shop/items/{id}", "/api/v3/shop/items/{id}", "/v1/shop/items"}
	all := append([]string{"/api/v1/misc"}, mounted...)
	if got := slices.Sorted(maps.Keys(tsRoutes(t, dir))); !slices.Equal(got, all) {
		t.Fatalf("all: %v", got)
	}
	for _, file := range []string{"app.module.ts", "routes.ts", "shop.ts", "items.ts", "main.ts", "misc.ts"} {
		want := mounted
		switch file {
		case "main.ts":
			want = all
		case "misc.ts":
			want = []string{"/api/v1/misc"}
		}
		c, err := New().ParseChanged(dir, []string{file})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, ep := range c.Endpoints {
			got = append(got, ep.Path)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", file, got, want)
		}
	}
}
