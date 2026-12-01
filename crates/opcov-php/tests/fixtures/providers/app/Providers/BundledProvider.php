<?php

namespace App\Providers;

use App\Services\BundledService;
use Illuminate\Support\ServiceProvider;

class BundledProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('bundled', function () {
            return new BundledService();
        });
    }
}
