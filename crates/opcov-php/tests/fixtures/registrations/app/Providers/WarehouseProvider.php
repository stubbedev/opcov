<?php

namespace App\Providers;

use Illuminate\Support\Facades\DB;
use Illuminate\Support\ServiceProvider;

class WarehouseProvider extends ServiceProvider
{
    public function boot(): void
    {
        DB::extend('clickhouse', function (array $config, string $name) {
            return null;
        });
    }
}
