<?php

namespace App\Providers;

use App\Services\ReplacedService;
use Illuminate\Support\ServiceProvider;

class ReplacedProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('replaced', function () {
            return new ReplacedService();
        });
    }
}
