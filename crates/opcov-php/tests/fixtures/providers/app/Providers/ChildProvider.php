<?php

namespace App\Providers;

use App\Services\ChildService;
use Illuminate\Support\ServiceProvider;

class ChildProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('child', function () {
            return new ChildService();
        });
    }
}
