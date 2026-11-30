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
