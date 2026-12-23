<?php

use App\Http\Middleware\Maybe;
use App\Http\Middleware\Measure;
use App\Http\Middleware\Prefixed;
use App\Http\Middleware\Removed;
use App\Http\Middleware\Trim;
use App\Http\Middleware\WebOnly;
use App\Services\Ledger;
use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Exceptions;
use Illuminate\Foundation\Configuration\Middleware;
use Illuminate\Foundation\Http\Middleware\TrimStrings;
use Illuminate\Support\Facades\Route;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(
        web: __DIR__ . '/../routes/web.php',
        api: [__DIR__ . '/../routes/api.php'],
        commands: __DIR__ . '/../routes/console.php',
        channels: __DIR__ . '/../routes/channels.php',
        health: '/up',
        then: function () {
            Route::middleware('web')->group(base_path('routes/then.php'));
        },
    )
    ->withMiddleware(function (Middleware $middleware): void {
        $measured = [Measure::class];
        $middleware->append([...$measured]);
        $middleware->prepend(Prefixed::class);
        $middleware->replace(TrimStrings::class, Trim::class);
        $middleware->append(Removed::class);
        $middleware->remove(Removed::class);
        $middleware->web(append: [WebOnly::class]);
        if (getenv('MAYBE') !== false) {
            $middleware->append(Maybe::class);
        }
    })
    ->withExceptions(function (Exceptions $exceptions): void {
        $exceptions->report(fn (Throwable $error) => Ledger::failure($error));
    })
    ->create();
