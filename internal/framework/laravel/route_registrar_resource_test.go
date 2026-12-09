package laravel

import "testing"

// RouteRegistrar::resource passes the registrar's attributes as the
// resource's options ($this->attributes + $options), and
// ResourceRegistrar::getResourceRouteName adds a dot after `as`.
func TestAResourceOffARegistrarChainTakesItsNameAsAnOption(t *testing.T) {
	routes := readRoutes(t, `Route::as('admin')->resource('photos', PhotoController::class)->only('index');
Route::name('api.')->apiResource('tags', PhotoController::class)->only('index');
Route::prefix('admin')->resource('users', UserController::class)->only('index');
Route::as('x')->resource('posts', PhotoController::class, ['as' => 'ignored'])->only('index');
Route::name('outer.')->group(function () {
    Route::as('inner')->resource('pages', PhotoController::class)->only('index');
});
`)
	assertRouteNames(t, routes, "admin.photos.index", "api..tags.index", "users.index", "x.posts.index", "outer.inner.pages.index")
	if got := routes["users.index"].Path; got != "/users" {
		t.Errorf("a registrar prefix doesn't reach a resource: path = %q, want /users", got)
	}
}

func TestRouteHandlersUnderAGroupNamespace(t *testing.T) {
	routes := readRoutes(t, `Route::namespace($ns)->group(function () {
    Route::get('/', 'HomeController@index')->name('home');
});
Route::namespace('App\Http\Controllers')->group(function () {
    Route::get('/a', 'App\Http\Controllers\HomeController@index')->name('full');
    Route::get('/b', 'HomeController@index')->name('short');
});
`)
	if got := routes["home"].HandlerFQN; got != "" {
		t.Errorf("home: handler %q, want none under a namespace that isn't a literal", got)
	}
	for _, name := range []string{"full", "short"} {
		if got := routes[name].HandlerFQN; got != `App\Http\Controllers\HomeController` {
			t.Errorf("%s: handler %q, want App\\Http\\Controllers\\HomeController", name, got)
		}
	}
}
