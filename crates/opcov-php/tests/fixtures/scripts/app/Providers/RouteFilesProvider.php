<?php

namespace App\Providers;

use Illuminate\Support\Facades\Route;
use Illuminate\Support\ServiceProvider;

final class RouteFilesProvider extends ServiceProvider
{
    public function boot(): void
    {
        $this->routes(base_path('routes/instance.php'));
    }

    private function routes(string $file): void
    {
        Route::middleware('web')->group($file);
    }
}
