<?php

use App\Http\Controllers\ProfileController;
use App\Http\Middleware\Audit;
use App\Http\Middleware\Tracked;
use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Middleware;
use Illuminate\Support\Facades\Route;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(
        web: __DIR__ . '/../routes/web.php',
        api: __DIR__ . '/../routes/api.php',
        then: function () {
            Route::get('/up-check', [ProfileController::class, 'check'])->name('up.check');
            Route::prefix('back')
                ->name('back.')
                ->group(base_path('routes/back.php'));
        },
    )
    ->withMiddleware(function (Middleware $middleware): void {
        $middleware->alias(['audited' => Audit::class]);
        $middleware->web(append: [Tracked::class]);
        $middleware->group('reporting', ['audited', 'auth:web']);
    })
    ->create();
