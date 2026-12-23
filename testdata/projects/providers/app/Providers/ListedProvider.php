<?php

namespace App\Providers;

use App\Services\ListedService;
use Illuminate\Support\ServiceProvider;

class ListedProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('listed', function () {
            return new ListedService();
        });
    }
}
