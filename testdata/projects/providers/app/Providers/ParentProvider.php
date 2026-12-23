<?php

namespace App\Providers;

use Illuminate\Support\ServiceProvider;

class ParentProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->registerChildren();
    }

    public function boot(): void
    {
        $this->app->register(BootedProvider::class);
    }

    private function registerChildren(): void
    {
        $this->app->register(ChildProvider::class);
    }
}
