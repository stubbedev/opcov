<?php

namespace App\Providers;

use Illuminate\Support\ServiceProvider;

class GateProvider extends ServiceProvider
{
    public function register(): void
    {
        if ($this->app->environment('local')) {
            $this->app->register(LocalMailProvider::class);
        }
    }
}
