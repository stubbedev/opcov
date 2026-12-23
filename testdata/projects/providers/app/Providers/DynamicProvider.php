<?php

namespace App\Providers;

use Illuminate\Support\ServiceProvider;

class DynamicProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->register(config('extra.provider'));
    }
}
