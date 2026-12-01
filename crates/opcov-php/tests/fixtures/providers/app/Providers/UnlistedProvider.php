<?php

namespace App\Providers;

use App\Services\UnlistedService;
use Illuminate\Support\ServiceProvider;

class UnlistedProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton('unlisted', function () {
            return new UnlistedService();
        });
    }
}
