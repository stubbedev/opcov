<?php

namespace App\Providers;

use Illuminate\Support\Facades\DB;
use Illuminate\Support\ServiceProvider;

class AnalyticsProvider extends ServiceProvider
{
    public function boot(): void
    {
        DB::extend('analytics', function (array $config, string $name) {
            return null;
        });
    }
}
