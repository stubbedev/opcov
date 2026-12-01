<?php

namespace App\Providers;

use App\Services\ExceptedService;
use Illuminate\Support\ServiceProvider;

class ExceptedProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('excepted', function () {
            return new ExceptedService();
        });
    }
}
