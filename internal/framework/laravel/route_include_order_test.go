package laravel

import "testing"

// zone.php is reached only through web.php's closure, which the reader
// doesn't walk into, so it is read on its own; admin.php, which zone.php
// includes, must then be read under zone.php's group, not on its own first.
func TestARouteFileReachedOnlyThroughAnUnreadIncluderKeepsItsGroup(t *testing.T) {
	idx := indexRouteFiles(t, map[string]string{
		"admin.php": adminRoutes,
		"web.php":   routeTestHeader + `Route::get('/', function () { require __DIR__.'/zone.php'; })->name('home');`,
		"zone.php":  routeTestHeader + `Route::name('admin.')->group(base_path('routes/admin.php'));`,
	})
	assertIndexedRoutes(t, idx, map[string]string{"home": "/ web.php", "admin.users": "/users admin.php"})
}
