<?php

namespace App\Providers;

use App\Services\BootedService;
use Illuminate\Support\ServiceProvider;

class BootedProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('booted', function () {
            return new BootedService();
        });
    }
}
