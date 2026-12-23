<?php

namespace App\Providers;

use App\Services\LazyService;
use Illuminate\Contracts\Support\DeferrableProvider;
use Illuminate\Support\ServiceProvider;

class LazyProvider extends ServiceProvider implements DeferrableProvider
{
    public function register(): void
    {
        $this->app->singleton('lazy', function () {
            return new LazyService();
        });
    }

    public function provides(): array
    {
        return ['lazy'];
    }
}
