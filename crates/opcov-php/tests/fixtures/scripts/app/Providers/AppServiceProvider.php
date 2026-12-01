<?php

namespace App\Providers;

use Illuminate\Support\Facades\File;
use Illuminate\Support\ServiceProvider;

final class AppServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        $this->loadRoutesFrom(__DIR__ . '/../../routes/extra.php');
        File::requireOnce(base_path('routes/required.php'));
        $this->loadViewsFrom(__DIR__ . '/../../resources/views/admin', 'admin');
        $this->loadMigrationsFrom(__DIR__ . '/../../modules/billing/migrations');
        $this->app->afterResolving('migrator', fn ($migrator) => $migrator->path(base_path('modules/billing/schema')));
    }
}
