<?php

use App\Http\Controllers\OrderController;
use App\Providers\ModuleProvider;
use App\Services\Ledger;
use Illuminate\Support\Facades\Route;

Route::get('/orders', [OrderController::class, 'index']);
Route::get('/ledger', fn () => Ledger::record('web'));

require __DIR__ . '/web/nested.php';

foreach (glob(__DIR__ . '/modules/*.php') as $module) {
    require $module;
}

Route::group([], ModuleProvider::routesPath());

require $undecided;

\App\Support\Routes::register(__DIR__ . '/helped.php');
\App\Support\AdminRoutes::register(__DIR__ . '/inherited.php');

$listed = [__DIR__ . '/listed/one.php'];
foreach ($listed as $file) {
    require $file;
}

array_map(fn ($file) => require $file, [__DIR__ . '/listed/two.php']);

foreach (scandir(__DIR__ . '/scanned') as $name) {
    if (str_ends_with($name, '.php')) {
        require __DIR__ . '/scanned/' . $name;
    }
}

foreach (\Symfony\Component\Finder\Finder::create()->files()->in(__DIR__ . '/found')->name('*.php') as $found) {
    require $found->getRealPath();
}

foreach (\Illuminate\Support\Facades\File::allFiles(__DIR__ . '/all') as $every) {
    require $every->getPathname();
}
