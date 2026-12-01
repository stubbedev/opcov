<?php

namespace App\Providers;

use App\Services\BuiltService;
use Illuminate\Support\ServiceProvider;

class BuiltProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('built', function () {
            return new BuiltService();
        });
    }
}
