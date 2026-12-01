<?php

namespace App\Providers;

use App\Services\ConfiguredService;
use Illuminate\Support\ServiceProvider;

class ConfiguredProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('configured', function () {
            return new ConfiguredService();
        });
    }
}
